package services

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"filippo.io/age/armor"
	pkgGit "github.com/gitmultiverse/gitmultiverse/pkg/git"
	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

const (
	envVaultVersionHeader = "# GITM-VAULT-VER=1"
	envVaultDEKPrefix     = "# GITM-DEK-AGE="
	envVaultRecipPrefix   = "# GITM-RECIPIENTS="
	envEncValuePrefix     = "enc:v1:"
	envVaultBanner        = "# --- GitMultiverse Encrypted Vault (safe to commit to Git) ---"
	maxEnvFileBytes       = 2 * 1024 * 1024
)

var (
	validGitHubHandleRe = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	validEnvKeyRe       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// EnvEntry represents a single logical line/assignment in a .env or .env.gitm file.
type EnvEntry struct {
	Kind          string `json:"kind"` // "comment", "blank", "var"
	RawLine       string `json:"rawLine,omitempty"`
	HasExport     bool   `json:"hasExport,omitempty"`
	Key           string `json:"key,omitempty"`
	Value         string `json:"value,omitempty"`
	InlineComment string `json:"inlineComment,omitempty"`
	Encrypted     bool   `json:"encrypted"`
}

// EnvKeyPreview exposes safe metadata + masked display for UI inspection without dumping secrets.
type EnvKeyPreview struct {
	Key         string `json:"key"`
	MaskedValue string `json:"maskedValue"`
	Encrypted   bool   `json:"encrypted"`
}

// EnvFileSummary describes a repository .env or .env.gitm file safely.
type EnvFileSummary struct {
	Name          string          `json:"name"`
	Kind          string          `json:"kind"` // "plaintext", "vault", "sealed", "template"
	GitIgnored    bool            `json:"gitIgnored"`
	SizeBytes     int64           `json:"sizeBytes"`
	VarCount      int             `json:"varCount"`
	EncryptedCount int            `json:"encryptedCount"`
	HasVaultMate  bool            `json:"hasVaultMate"`
	Keys          []EnvKeyPreview `json:"keys"`
}

// EnvLockResult summarizes a `gitm env lock` or `rotate` operation.
type EnvLockResult struct {
	SourceFile     string   `json:"sourceFile"`
	VaultFile      string   `json:"vaultFile"`
	VarCount       int      `json:"varCount"`
	RecipientCount int      `json:"recipientCount"`
	Recipients     []string `json:"recipients"`
	GitignoreAdded bool     `json:"gitignoreAdded"`
}

// SSHRecipientCandidate represents an SSH public key fetched or selected for sealing secrets.
type SSHRecipientCandidate struct {
	Source      string `json:"source"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"`
}

// EnsureRegularSafeFile validates via os.Lstat that targetPath is a regular non-symlink file
// within size limits (preventing .env -> ~/.ssh/id_ed25519 symlink trap attacks).
func EnsureRegularSafeFile(targetPath string, mustExist bool) (os.FileInfo, error) {
	if strings.TrimSpace(targetPath) == "" {
		return nil, errors.New("file path is required")
	}
	clean := filepath.Clean(targetPath)
	parent := filepath.Dir(clean)
	if pkgGit.IsSymlinkOrJunction(parent) {
		return nil, fmt.Errorf("refusing symlink/junction parent directory for %s", clean)
	}
	info, err := os.Lstat(clean)
	if err != nil {
		if !mustExist && os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || pkgGit.IsSymlinkOrJunction(clean) {
		return nil, fmt.Errorf("refusing symlink target file: %s", clean)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("refusing non-regular file: %s", clean)
	}
	if info.Size() > maxEnvFileBytes {
		return nil, fmt.Errorf("file exceeds safe 2 MiB env limit: %s", clean)
	}
	return info, nil
}

// ParseDotEnv parses plaintext or vault .env bytes while preserving comments, blank lines,
// export prefixes, inline comments, multiline quoted strings, and escape sequences.
func ParseDotEnv(data []byte) ([]EnvEntry, string, error) {
	raw := string(data)
	eol := "\n"
	if strings.Contains(raw, "\r\n") {
		eol = "\r\n"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	// Strip UTF-8 BOM if present
	norm = strings.TrimPrefix(norm, "\xef\xbb\xbf")

	var entries []EnvEntry
	n := len(norm)
	i := 0
	for i < n {
		// Find current line end (for comments/blank/unquoted scan)
		lineEnd := strings.IndexByte(norm[i:], '\n')
		var line string
		nextIdx := n
		if lineEnd >= 0 {
			line = norm[i : i+lineEnd]
			nextIdx = i + lineEnd + 1
		} else {
			line = norm[i:]
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			entries = append(entries, EnvEntry{Kind: "blank"})
			i = nextIdx
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			entries = append(entries, EnvEntry{Kind: "comment", RawLine: strings.TrimRight(line, " \t")})
			i = nextIdx
			continue
		}

		// Assignment candidate: optional `export `
		work := line
		hasExport := false
		if leadTrim := strings.TrimLeft(work, " \t"); strings.HasPrefix(leadTrim, "export ") || strings.HasPrefix(leadTrim, "export\t") {
			hasExport = true
			work = strings.TrimLeft(leadTrim[len("export"):], " \t")
		} else {
			work = leadTrim
		}
		eqIdx := strings.IndexByte(work, '=')
		if eqIdx <= 0 {
			entries = append(entries, EnvEntry{Kind: "comment", RawLine: strings.TrimRight(line, " \t")})
			i = nextIdx
			continue
		}
		key := strings.TrimSpace(work[:eqIdx])
		if !validEnvKeyRe.MatchString(key) {
			return nil, eol, fmt.Errorf("invalid env variable name %q", key)
		}

		// Compute absolute offset in norm right after '='
		eqAbs := strings.IndexByte(norm[i:], '=')
		valStart := i + eqIdx + 1
		if eqAbs >= 0 {
			valStart = i + eqAbs + 1
		}
		for valStart < n && (norm[valStart] == ' ' || norm[valStart] == '\t') {
			valStart++
		}

		var val string
		var inlineComment string
		var consumedTo int

		if valStart < n && (norm[valStart] == '"' || norm[valStart] == '\'') {
			quote := norm[valStart]
			var valBuf strings.Builder
			pos := valStart + 1
			closed := false
			for pos < n {
				ch := norm[pos]
				if quote == '"' && ch == '\\' && pos+1 < n {
					nxt := norm[pos+1]
					switch nxt {
					case 'n':
						valBuf.WriteByte('\n')
					case 'r':
						valBuf.WriteByte('\r')
					case 't':
						valBuf.WriteByte('\t')
					case '"', '\\', '$':
						valBuf.WriteByte(nxt)
					case '\n':
						// Line continuation
					default:
						valBuf.WriteByte('\\')
						valBuf.WriteByte(nxt)
					}
					pos += 2
					continue
				}
				if ch == quote {
					closed = true
					pos++
					break
				}
				valBuf.WriteByte(ch)
				pos++
			}
			if !closed {
				return nil, eol, fmt.Errorf("unterminated quoted value for key %s", key)
			}
			val = valBuf.String()
			tailEnd := strings.IndexByte(norm[pos:], '\n')
			if tailEnd >= 0 {
				tail := strings.TrimSpace(norm[pos : pos+tailEnd])
				if strings.HasPrefix(tail, "#") {
					inlineComment = tail
				}
				consumedTo = pos + tailEnd + 1
			} else {
				tail := strings.TrimSpace(norm[pos:])
				if strings.HasPrefix(tail, "#") {
					inlineComment = tail
				}
				consumedTo = n
			}
		} else {
			// Unquoted value on single line; stop comment at first unescaped ` #` or `\t#`
			rawVal := ""
			if valStart <= nextIdx {
				endSlice := nextIdx
				if lineEnd >= 0 {
					endSlice = nextIdx - 1
				}
				if valStart <= endSlice {
					rawVal = norm[valStart:endSlice]
				}
			}
			if cIdx := findUnquotedCommentStart(rawVal); cIdx >= 0 {
				inlineComment = strings.TrimSpace(rawVal[cIdx:])
				val = strings.TrimSpace(rawVal[:cIdx])
			} else {
				val = strings.TrimSpace(rawVal)
			}
			consumedTo = nextIdx
		}

		entries = append(entries, EnvEntry{
			Kind:          "var",
			HasExport:     hasExport,
			Key:           key,
			Value:         val,
			InlineComment: inlineComment,
			Encrypted:     strings.HasPrefix(val, envEncValuePrefix),
		})
		i = consumedTo
	}
	return entries, eol, nil
}

func findUnquotedCommentStart(s string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t') {
			return i
		}
	}
	return -1
}

// SerializeDotEnv renders parsed entries deterministically using the specified EOL.
func SerializeDotEnv(entries []EnvEntry, eol string) string {
	if eol != "\r\n" {
		eol = "\n"
	}
	var out strings.Builder
	for _, e := range entries {
		switch e.Kind {
		case "blank":
			out.WriteString(eol)
		case "comment":
			out.WriteString(e.RawLine)
			out.WriteString(eol)
		case "var":
			if e.HasExport {
				out.WriteString("export ")
			}
			out.WriteString(e.Key)
			out.WriteByte('=')
			out.WriteString(formatDotEnvValue(e.Value))
			if e.InlineComment != "" {
				out.WriteByte(' ')
				out.WriteString(e.InlineComment)
			}
			out.WriteString(eol)
		}
	}
	return out.String()
}

func formatDotEnvValue(val string) string {
	if val == "" {
		return `""`
	}
	needsQuotes := strings.ContainsAny(val, " \t\r\n#\"'\\$`!") || strings.HasPrefix(val, envEncValuePrefix)
	if !needsQuotes {
		return val
	}
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(val); i++ {
		switch val[i] {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(val[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// IsVerifiedEncryptedVaultContent returns true ONLY when bytes are an authenticated
// armored age payload OR a valid .env.gitm vault where EVERY variable starts with enc:v1:.
func IsVerifiedEncryptedVaultContent(data []byte) bool {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, armor.Header) && strings.Contains(trimmed, "-----END AGE ENCRYPTED FILE-----") {
		return true
	}
	entries, _, err := ParseDotEnv(data)
	if err != nil {
		return false
	}
	hasVer := false
	hasDEK := false
	varCount := 0
	for _, e := range entries {
		switch e.Kind {
		case "comment":
			if strings.TrimSpace(e.RawLine) == envVaultVersionHeader {
				hasVer = true
			}
			if strings.HasPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix) {
				hasDEK = true
			}
		case "var":
			varCount++
			if !strings.HasPrefix(e.Value, envEncValuePrefix) {
				return false
			}
		}
	}
	return hasVer && hasDEK && varCount > 0
}

// IsVerifiedEncryptedVaultFile checks a disk regular file (no symlinks) safely.
func IsVerifiedEncryptedVaultFile(absPath string) bool {
	if _, err := EnsureRegularSafeFile(absPath, true); err != nil {
		return false
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return false
	}
	return IsVerifiedEncryptedVaultContent(data)
}

func envIdentityFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", errors.New("cannot resolve user home directory")
	}
	return filepath.Join(home, ".config", "gitmultiverse", "env_vault_identity.key"), nil
}

// EnsureLocalEnvIdentity loads or generates this machine's post-quantum age HybridIdentity,
// protected at rest via the OS-sealed device master key (Windows DPAPI / 0600 file).
func EnsureLocalEnvIdentity() (*age.HybridIdentity, error) {
	idPath, err := envIdentityFilePath()
	if err != nil {
		return nil, err
	}
	mk, err := GetOrCreateDeviceMasterKey()
	if err != nil {
		return nil, err
	}
	encSvc, err := NewEncryptionService(mk)
	if err != nil {
		return nil, err
	}

	if fi, lErr := EnsureRegularSafeFile(idPath, false); lErr != nil {
		return nil, lErr
	} else if fi != nil {
		raw, rErr := os.ReadFile(idPath)
		if rErr != nil {
			return nil, rErr
		}
		plain, dErr := encSvc.Decrypt(strings.TrimSpace(string(raw)))
		if dErr != nil {
			return nil, fmt.Errorf("failed to decrypt local env vault identity: %w", dErr)
		}
		id, pErr := age.ParseHybridIdentity(strings.TrimSpace(plain))
		if pErr != nil {
			return nil, fmt.Errorf("invalid stored env vault identity: %w", pErr)
		}
		return id, nil
	}

	id, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, fmt.Errorf("generate vault identity: %w", err)
	}
	sealed, err := encSvc.Encrypt(id.String())
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(idPath), 0700); err != nil {
		return nil, err
	}
	if err := writePrivateFileAtomic(idPath, []byte(sealed)); err != nil {
		return nil, err
	}
	return id, nil
}

// FetchGitHubSSHRecipients fetches SSH public keys from https://github.com/<username>.keys,
// filtering to strong Ed25519 keys by default (rejecting weak RSA unless allowRSA is true).
func FetchGitHubSSHRecipients(ctx context.Context, username string, allowRSA bool) ([]SSHRecipientCandidate, error) {
	handle := strings.TrimSpace(strings.TrimPrefix(username, "github:"))
	if !validGitHubHandleRe.MatchString(handle) {
		return nil, fmt.Errorf("invalid GitHub username %q", username)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(os.Getenv("GITM_GITHUB_URL")), "/")
	if baseURL == "" {
		baseURL = "https://github.com"
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, baseURL+"/"+handle+".keys", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GitMultiverse-CLI")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to query GitHub SSH keys for %s: %w", handle, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github returned HTTP %d for %s.keys", resp.StatusCode, handle)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128*1024))
	if err != nil {
		return nil, err
	}
	return ParseSSHCandidateLines("github:"+handle, string(body), allowRSA), nil
}

// ParseSSHCandidateLines parses authorized_keys-formatted lines and filters strong key types.
func ParseSSHCandidateLines(sourceLabel, rawKeys string, allowRSA bool) []SSHRecipientCandidate {
	var candidates []SSHRecipientCandidate
	sc := bufio.NewScanner(strings.NewReader(rawKeys))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pubKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil {
			continue
		}
		kt := pubKey.Type()
		if kt != "ssh-ed25519" && (!allowRSA || kt != "ssh-rsa") {
			continue
		}
		if _, pErr := agessh.ParseRecipient(line); pErr != nil { //nolint:staticcheck // Intentional compatibility with ssh-ed25519/ssh-rsa teammate keys alongside local PQ HybridIdentity.
			continue
		}
		candidates = append(candidates, SSHRecipientCandidate{
			Source:      sourceLabel,
			KeyType:     kt,
			Fingerprint: ssh.FingerprintSHA256(pubKey),
			PublicKey:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pubKey))),
		})
	}
	return candidates
}

// ParseRecipientStrings converts native age keys (age1.../age1pq...) and ssh-* public keys to age.Recipients.
func ParseRecipientStrings(specs []string) ([]age.Recipient, []string, error) {
	seen := make(map[string]bool)
	var out []age.Recipient
	var labels []string
	for _, raw := range specs {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		var rec age.Recipient
		var label string
		var err error
		if strings.HasPrefix(s, "ssh-") {
			rec, err = agessh.ParseRecipient(s) //nolint:staticcheck // Intentional SSH key compatibility alongside PQ HybridRecipient.
			if pub, _, _, _, pErr := ssh.ParseAuthorizedKey([]byte(s)); pErr == nil {
				label = fmt.Sprintf("%s:%s", pub.Type(), ssh.FingerprintSHA256(pub))
			} else {
				label = s
			}
		} else {
			var recs []age.Recipient
			recs, err = age.ParseRecipients(strings.NewReader(s + "\n")) //nolint:staticcheck // Intentional support for both PQ age1pq and standard age1 recipients.
			if err == nil && len(recs) > 0 {
				rec = recs[0]
				if len(s) > 20 {
					label = s[:12] + "..." + s[len(s)-6:]
				} else {
					label = s
				}
			}
		}
		if err != nil || rec == nil {
			return nil, nil, fmt.Errorf("invalid encryption recipient %q: %w", raw, err)
		}
		if !seen[label] {
			seen[label] = true
			out = append(out, rec)
			labels = append(labels, label)
		}
	}
	if len(out) == 0 {
		return nil, nil, errors.New("at least one encryption recipient is required")
	}
	return out, labels, nil
}

// DefaultLocalSSHPublicKeys scans ~/.ssh/*.pub for strong Ed25519 public keys cleanly.
func DefaultLocalSSHPublicKeys() []SSHRecipientCandidate {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	sshDir := filepath.Join(home, ".ssh")
	entries, err := os.ReadDir(sshDir)
	if err != nil {
		return nil
	}
	var out []SSHRecipientCandidate
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".pub") {
			continue
		}
		pubPath := filepath.Join(sshDir, ent.Name())
		if _, fErr := EnsureRegularSafeFile(pubPath, true); fErr != nil {
			continue
		}
		b, rErr := os.ReadFile(pubPath)
		if rErr != nil {
			continue
		}
		out = append(out, ParseSSHCandidateLines(ent.Name(), string(b), false)...)
	}
	return out
}

// LoadLocalAgeIdentities collects this machine's local vault identity AND decrypts any
// readable ~/.ssh private keys (supporting passphrase-locked keys via env or interactive TTY).
func LoadLocalAgeIdentities(passphrasePrompt func(keyPath string) ([]byte, error)) ([]age.Identity, error) {
	var ids []age.Identity

	if localID, err := EnsureLocalEnvIdentity(); err == nil && localID != nil {
		ids = append(ids, localID)
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ids, nil
	}
	sshDir := filepath.Join(home, ".ssh")
	entries, err := os.ReadDir(sshDir)
	if err != nil {
		return ids, nil
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if strings.HasSuffix(low, ".pub") || reservedOpenSSHFilenames[low] || strings.HasPrefix(name, ".") {
			continue
		}
		privPath := filepath.Join(sshDir, name)
		if _, fErr := EnsureRegularSafeFile(privPath, true); fErr != nil {
			continue
		}
		pemBytes, rErr := os.ReadFile(privPath)
		if rErr != nil || !strings.Contains(string(pemBytes), "PRIVATE KEY-----") {
			continue
		}
		if id, pErr := agessh.ParseIdentity(pemBytes); pErr == nil && id != nil {
			ids = append(ids, id)
			continue
		}
		// Check passphrase-protected OpenSSH private key safely
		_, rawErr := ssh.ParseRawPrivateKey(pemBytes)
		var missingPass *ssh.PassphraseMissingError
		if errors.As(rawErr, &missingPass) {
			pubKey := missingPass.PublicKey
			if pubKey == nil {
				if pubBytes, pubErr := os.ReadFile(privPath + ".pub"); pubErr == nil {
					pubKey, _, _, _, _ = ssh.ParseAuthorizedKey(pubBytes)
				}
			}
			if pubKey != nil {
				p := privPath
				encID, eErr := agessh.NewEncryptedSSHIdentity(pubKey, pemBytes, func() ([]byte, error) {
					if envPass := os.Getenv("GITM_SSH_PASSPHRASE"); envPass != "" {
						return []byte(envPass), nil
					}
					if passphrasePrompt != nil {
						return passphrasePrompt(p)
					}
					return ReadTTYPassphrasePrompt(fmt.Sprintf("Enter passphrase for %s: ", name))
				})
				if eErr == nil && encID != nil {
					ids = append(ids, encID)
				}
			}
		}
	}
	return ids, nil
}

// ReadTTYPassphrasePrompt reads a secret passphrase from an interactive terminal without echoing,
// failing fast in headless/AI non-TTY environments and tests instead of hanging on CONIN$.
func ReadTTYPassphrasePrompt(label string) ([]byte, error) {
	if IsNonInteractiveEnv() || !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("SSH key requires passphrase in non-interactive shell; set GITM_SSH_PASSPHRASE or run interactively")
	}
	inF, outF, closeFn, err := OpenInteractiveTTY()
	if err != nil {
		return nil, fmt.Errorf("SSH key requires passphrase and no interactive TTY is available; set GITM_SSH_PASSPHRASE (%w)", err)
	}
	defer closeFn()
	_, _ = fmt.Fprint(outF, label)
	pass, rErr := term.ReadPassword(int(inF.Fd()))
	_, _ = fmt.Fprintln(outF)
	if rErr != nil {
		return nil, rErr
	}
	return pass, nil
}

func partitionAgeRecipients(recipients []age.Recipient) (pqRecs, stdRecs, scryptRecs []age.Recipient) {
	for _, r := range recipients {
		if r == nil {
			continue
		}
		switch r.(type) {
		case *age.HybridRecipient:
			pqRecs = append(pqRecs, r)
		case *age.ScryptRecipient:
			scryptRecs = append(scryptRecs, r)
		default:
			stdRecs = append(stdRecs, r)
		}
	}
	return pqRecs, stdRecs, scryptRecs
}

func hasSingleCompatibleAgeGroup(recipients []age.Recipient) bool {
	pqRecs, stdRecs, scryptRecs := partitionAgeRecipients(recipients)
	if len(scryptRecs) > 1 {
		return false
	}
	groups := 0
	if len(pqRecs) > 0 {
		groups++
	}
	if len(stdRecs) > 0 {
		groups++
	}
	if len(scryptRecs) > 0 {
		groups++
	}
	return groups == 1
}

func encryptSingleAgeGroup(data []byte, group []age.Recipient) (string, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, group...)
	if err != nil {
		return "", fmt.Errorf("wrap DEK with age: %w", err)
	}
	if _, err := w.Write(data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func wrapDEKWithAge(dek []byte, recipients []age.Recipient) (string, error) {
	pqRecs, stdRecs, scryptRecs := partitionAgeRecipients(recipients)
	var slots []string
	if len(pqRecs) > 0 {
		slot, err := encryptSingleAgeGroup(dek, pqRecs)
		if err != nil {
			return "", err
		}
		slots = append(slots, slot)
	}
	if len(stdRecs) > 0 {
		slot, err := encryptSingleAgeGroup(dek, stdRecs)
		if err != nil {
			return "", err
		}
		slots = append(slots, slot)
	}
	for _, sc := range scryptRecs {
		slot, err := encryptSingleAgeGroup(dek, []age.Recipient{sc})
		if err != nil {
			return "", err
		}
		slots = append(slots, slot)
	}
	if len(slots) == 0 {
		return "", errors.New("no valid age recipients provided")
	}
	return strings.Join(slots, "|"), nil
}

func unwrapDEKWithAge(b64Blob string, identities []age.Identity) ([]byte, error) {
	slots := strings.Split(strings.TrimSpace(b64Blob), "|")
	var lastErr error
	for _, slot := range slots {
		slot = strings.TrimSpace(slot)
		if slot == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(slot)
		if err != nil {
			lastErr = fmt.Errorf("corrupted vault DEK envelope: %w", err)
			continue
		}
		r, err := age.Decrypt(bytes.NewReader(raw), identities...)
		if err != nil {
			lastErr = err
			continue
		}
		dek, err := io.ReadAll(io.LimitReader(r, 128))
		if err != nil {
			lastErr = err
			continue
		}
		if len(dek) != 32 {
			zeroByteSlice(dek)
			lastErr = fmt.Errorf("invalid unwrapped DEK length %d", len(dek))
			continue
		}
		return dek, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("cannot unwrap vault DEK with local keys: %w", lastErr)
	}
	return nil, errors.New("empty vault DEK envelope")
}

const ageSlotsEnvelopeMagic = "GMSV1\n"

// encryptBytesWithAgeSlots encrypts a payload once with AES-256-GCM and wraps the 32-byte key
// into per-class age key slots so PQ Hybrid, SSH/X25519, and Scrypt recipients can coexist cleanly.
func encryptBytesWithAgeSlots(plaintext []byte, recipients []age.Recipient) ([]byte, error) {
	ck := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, ck); err != nil {
		return nil, err
	}
	defer zeroByteSlice(ck)

	wrappedKeys, err := wrapDEKWithAge(ck, recipients)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(ck)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	aad := []byte(ageSlotsEnvelopeMagic + wrappedKeys)
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)

	var out bytes.Buffer
	out.Grow(len(ageSlotsEnvelopeMagic) + len(wrappedKeys) + 1 + len(sealed))
	_, _ = out.WriteString(ageSlotsEnvelopeMagic)
	_, _ = out.WriteString(wrappedKeys)
	_ = out.WriteByte('\n')
	_, _ = out.Write(sealed)
	return out.Bytes(), nil
}

// decryptBytesWithAgeSlots opens either a GMSV1 multi-slot envelope or a raw age ciphertext.
func decryptBytesWithAgeSlots(blob []byte, identities []age.Identity, maxPlainBytes int64) ([]byte, error) {
	if len(identities) == 0 {
		return nil, errors.New("no decryption identities available")
	}
	if !bytes.HasPrefix(blob, []byte(ageSlotsEnvelopeMagic)) {
		dec, err := age.Decrypt(bytes.NewReader(blob), identities...)
		if err != nil {
			return nil, err
		}
		if maxPlainBytes > 0 {
			plain, rErr := io.ReadAll(io.LimitReader(dec, maxPlainBytes+1))
			if rErr != nil {
				return nil, rErr
			}
			if int64(len(plain)) > maxPlainBytes {
				zeroByteSlice(plain)
				return nil, fmt.Errorf("decrypted payload exceeds limit (%d bytes)", maxPlainBytes)
			}
			return plain, nil
		}
		return io.ReadAll(dec)
	}
	rest := blob[len(ageSlotsEnvelopeMagic):]
	nlIdx := bytes.IndexByte(rest, '\n')
	if nlIdx <= 0 || nlIdx >= 256*1024 {
		return nil, errors.New("corrupted encrypted slot header")
	}
	wrappedKeys := string(rest[:nlIdx])
	payload := rest[nlIdx+1:]

	ck, err := unwrapDEKWithAge(wrappedKeys, identities)
	if err != nil {
		return nil, err
	}
	defer zeroByteSlice(ck)

	block, err := aes.NewCipher(ck)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(payload) < ns+gcm.Overhead() {
		return nil, errors.New("truncated encrypted payload")
	}
	if maxPlainBytes > 0 && int64(len(payload)-ns-gcm.Overhead()) > maxPlainBytes {
		return nil, fmt.Errorf("encrypted payload exceeds size limit (%d bytes)", maxPlainBytes)
	}
	aad := []byte(ageSlotsEnvelopeMagic + wrappedKeys)
	plain, err := gcm.Open(nil, payload[:ns], payload[ns:], aad)
	if err != nil {
		return nil, fmt.Errorf("authenticated payload decryption failed: %w", err)
	}
	return plain, nil
}

func encryptVaultValue(dek []byte, keyName, plaintext string) (string, error) {
	block, err := aes.NewCipher(dek)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), []byte("gitm-env:"+keyName))
	return envEncValuePrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptVaultValue(dek []byte, keyName, encVal string) (string, error) {
	if !strings.HasPrefix(encVal, envEncValuePrefix) {
		return encVal, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encVal, envEncValuePrefix))
	if err != nil {
		return "", fmt.Errorf("decode encrypted value for %s: %w", keyName, err)
	}
	block, err := aes.NewCipher(dek)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", fmt.Errorf("truncated encrypted value for %s", keyName)
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte("gitm-env:"+keyName))
	if err != nil {
		return "", fmt.Errorf("decrypt %s (key mismatch or tampered value): %w", keyName, err)
	}
	return string(plain), nil
}

// LockEnvFile encrypts a plaintext .env file into a diff-readable .env.gitm vault safely
// and adds plaintext .env* ignores to repo .gitignore when inside a Git worktree.
func LockEnvFile(repoDir, srcEnvPath, outVaultPath string, extraRecipientSpecs []string, ensureIgnore bool) (*EnvLockResult, error) {
	if strings.TrimSpace(srcEnvPath) == "" {
		srcEnvPath = ".env"
	}
	absSrc := srcEnvPath
	if !filepath.IsAbs(absSrc) && strings.TrimSpace(repoDir) != "" {
		absSrc = filepath.Join(repoDir, srcEnvPath)
	}
	absSrc = filepath.Clean(absSrc)
	if _, err := EnsureRegularSafeFile(absSrc, true); err != nil {
		return nil, fmt.Errorf("unsafe source env file: %w", err)
	}
	if strings.TrimSpace(outVaultPath) == "" {
		outVaultPath = absSrc + ".gitm"
	} else if !filepath.IsAbs(outVaultPath) && strings.TrimSpace(repoDir) != "" {
		outVaultPath = filepath.Join(repoDir, outVaultPath)
	}
	outVaultPath = filepath.Clean(outVaultPath)
	if _, err := EnsureRegularSafeFile(outVaultPath, false); err != nil {
		return nil, fmt.Errorf("unsafe vault output path: %w", err)
	}

	raw, err := os.ReadFile(absSrc)
	if err != nil {
		return nil, err
	}
	entries, eol, err := ParseDotEnv(raw)
	if err != nil {
		return nil, err
	}

	localID, err := EnsureLocalEnvIdentity()
	if err != nil {
		return nil, err
	}
	specs := []string{localID.Recipient().String()}
	for _, pub := range DefaultLocalSSHPublicKeys() {
		specs = append(specs, pub.PublicKey)
	}
	specs = append(specs, extraRecipientSpecs...)

	recipients, labels, err := ParseRecipientStrings(specs)
	if err != nil {
		return nil, err
	}

	dek := make([]byte, 32)
	if _, rErr := io.ReadFull(rand.Reader, dek); rErr != nil {
		return nil, rErr
	}
	defer zeroByteSlice(dek)

	wrappedDEK, err := wrapDEKWithAge(dek, recipients)
	if err != nil {
		return nil, err
	}

	var outEntries []EnvEntry
	outEntries = append(outEntries,
		EnvEntry{Kind: "comment", RawLine: envVaultBanner},
		EnvEntry{Kind: "comment", RawLine: envVaultVersionHeader},
		EnvEntry{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
		EnvEntry{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
	)

	varCount := 0
	for _, e := range entries {
		if e.Kind == "comment" {
			t := strings.TrimSpace(e.RawLine)
			if t == envVaultBanner || t == envVaultVersionHeader || strings.HasPrefix(t, envVaultDEKPrefix) || strings.HasPrefix(t, envVaultRecipPrefix) {
				continue
			}
			outEntries = append(outEntries, e)
			continue
		}
		if e.Kind != "var" {
			outEntries = append(outEntries, e)
			continue
		}
		plainVal := e.Value
		if e.Encrypted {
			outEntries = append(outEntries, e)
			varCount++
			continue
		}
		encVal, cErr := encryptVaultValue(dek, e.Key, plainVal)
		if cErr != nil {
			return nil, cErr
		}
		e.Value = encVal
		e.Encrypted = true
		outEntries = append(outEntries, e)
		varCount++
	}
	if varCount == 0 {
		return nil, fmt.Errorf("no variables found in %s", filepath.Base(absSrc))
	}

	serialized := SerializeDotEnv(outEntries, eol)
	if wErr := writePrivateFileAtomic(outVaultPath, []byte(serialized)); wErr != nil {
		return nil, wErr
	}

	giAdded := false
	if ensureIgnore && strings.TrimSpace(repoDir) != "" && pkgGit.IsValidGitWorktree(repoDir) {
		giAdded = ensureGitignoreHasEnvRules(repoDir)
	}

	return &EnvLockResult{
		SourceFile:     absSrc,
		VaultFile:      outVaultPath,
		VarCount:       varCount,
		RecipientCount: len(recipients),
		Recipients:     labels,
		GitignoreAdded: giAdded,
	}, nil
}

// DecryptVaultEntries decrypts an encrypted .env.gitm file into memory entries + EOL.
func DecryptVaultEntries(vaultPath string, passphrasePrompt func(string) ([]byte, error)) ([]EnvEntry, string, []byte, error) {
	if _, err := EnsureRegularSafeFile(vaultPath, true); err != nil {
		return nil, "\n", nil, err
	}
	raw, err := os.ReadFile(vaultPath)
	if err != nil {
		return nil, "\n", nil, err
	}
	entries, eol, err := ParseDotEnv(raw)
	if err != nil {
		return nil, eol, nil, err
	}
	wrappedDEK := ""
	for _, e := range entries {
		if e.Kind == "comment" && strings.HasPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix) {
			wrappedDEK = strings.TrimPrefix(strings.TrimSpace(e.RawLine), envVaultDEKPrefix)
			break
		}
	}
	if wrappedDEK == "" {
		return nil, eol, nil, fmt.Errorf("%s is not a valid GitMultiverse encrypted vault (missing DEK header)", filepath.Base(vaultPath))
	}

	ids, err := LoadLocalAgeIdentities(passphrasePrompt)
	if err != nil {
		return nil, eol, nil, err
	}
	dek, err := unwrapDEKWithAge(wrappedDEK, ids)
	if err != nil {
		return nil, eol, nil, err
	}

	decrypted := make([]EnvEntry, 0, len(entries))
	for _, e := range entries {
		if e.Kind == "comment" {
			t := strings.TrimSpace(e.RawLine)
			if t == envVaultBanner || t == envVaultVersionHeader || strings.HasPrefix(t, envVaultDEKPrefix) || strings.HasPrefix(t, envVaultRecipPrefix) {
				continue
			}
		}
		if e.Kind == "var" && strings.HasPrefix(e.Value, envEncValuePrefix) {
			plain, dErr := decryptVaultValue(dek, e.Key, e.Value)
			if dErr != nil {
				zeroByteSlice(dek)
				return nil, eol, nil, dErr
			}
			e.Value = plain
			e.Encrypted = false
		}
		decrypted = append(decrypted, e)
	}
	return decrypted, eol, dek, nil
}

// UnlockEnvFile materializes a .env.gitm vault back to plaintext .env (0600, symlink-safe).
func UnlockEnvFile(vaultPath, outPlainPath string, overwrite bool, passphrasePrompt func(string) ([]byte, error)) (string, int, error) {
	if strings.TrimSpace(outPlainPath) == "" {
		outPlainPath = strings.TrimSuffix(vaultPath, ".gitm")
		if outPlainPath == vaultPath {
			outPlainPath = vaultPath + ".decrypted"
		}
	}
	if info, err := EnsureRegularSafeFile(outPlainPath, false); err != nil {
		return "", 0, err
	} else if info != nil && !overwrite {
		return "", 0, fmt.Errorf("target file %s already exists (pass --force to overwrite)", outPlainPath)
	}

	entries, eol, dek, err := DecryptVaultEntries(vaultPath, passphrasePrompt)
	if err != nil {
		return "", 0, err
	}
	zeroByteSlice(dek)

	count := 0
	for _, e := range entries {
		if e.Kind == "var" {
			count++
		}
	}
	serialized := SerializeDotEnv(entries, eol)
	if err := writePrivateFileAtomic(outPlainPath, []byte(serialized)); err != nil {
		return "", 0, err
	}
	return outPlainPath, count, nil
}

// RotateEnvFile replaces the DEK in .env.gitm with a fresh random DEK wrapped ONLY for the active recipient set.
func RotateEnvFile(repoDir, vaultPath string, recipientSpecs []string, includeLocalMachine bool, passphrasePrompt func(string) ([]byte, error)) (*EnvLockResult, error) {
	entries, eol, oldDEK, err := DecryptVaultEntries(vaultPath, passphrasePrompt)
	if err != nil {
		return nil, err
	}
	zeroByteSlice(oldDEK)

	var specs []string
	if includeLocalMachine {
		if localID, lErr := EnsureLocalEnvIdentity(); lErr == nil && localID != nil {
			specs = append(specs, localID.Recipient().String())
		}
		for _, pub := range DefaultLocalSSHPublicKeys() {
			specs = append(specs, pub.PublicKey)
		}
	}
	specs = append(specs, recipientSpecs...)

	recipients, labels, err := ParseRecipientStrings(specs)
	if err != nil {
		return nil, err
	}
	newDEK := make([]byte, 32)
	if _, rErr := io.ReadFull(rand.Reader, newDEK); rErr != nil {
		return nil, rErr
	}
	defer zeroByteSlice(newDEK)

	wrappedDEK, err := wrapDEKWithAge(newDEK, recipients)
	if err != nil {
		return nil, err
	}

	outEntries := []EnvEntry{
		{Kind: "comment", RawLine: envVaultBanner},
		{Kind: "comment", RawLine: envVaultVersionHeader},
		{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
		{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
	}
	varCount := 0
	for _, e := range entries {
		if e.Kind == "var" {
			encVal, cErr := encryptVaultValue(newDEK, e.Key, e.Value)
			if cErr != nil {
				return nil, cErr
			}
			e.Value = encVal
			e.Encrypted = true
			varCount++
		}
		outEntries = append(outEntries, e)
	}
	if err := writePrivateFileAtomic(vaultPath, []byte(SerializeDotEnv(outEntries, eol))); err != nil {
		return nil, err
	}
	return &EnvLockResult{
		SourceFile:     vaultPath,
		VaultFile:      vaultPath,
		VarCount:       varCount,
		RecipientCount: len(recipients),
		Recipients:     labels,
	}, nil
}

// RunWithVaultEnv loads secrets from vaultPath (or safe regular .env), injects them into cmd's
// environment strictly in RAM (or ephemeral scrubbed temp file when materializeEphemeral is true),
// executes cmdArgs, and exits cleanly with the child exit code.
func RunWithVaultEnv(ctx context.Context, envPath string, cmdArgs []string, materializeEphemeral bool, passphrasePrompt func(string) ([]byte, error)) (int, error) {
	if len(cmdArgs) == 0 {
		return 1, errors.New("command is required after `--` (e.g., gitm env run -- npm run dev)")
	}
	if _, err := EnsureRegularSafeFile(envPath, true); err != nil {
		return 1, err
	}

	var entries []EnvEntry
	var eol string
	var err error
	if IsVerifiedEncryptedVaultFile(envPath) {
		var dek []byte
		entries, eol, dek, err = DecryptVaultEntries(envPath, passphrasePrompt)
		if err != nil {
			return 1, err
		}
		zeroByteSlice(dek)
	} else {
		raw, rErr := os.ReadFile(envPath)
		if rErr != nil {
			return 1, rErr
		}
		entries, eol, err = ParseDotEnv(raw)
		zeroByteSlice(raw)
		if err != nil {
			return 1, err
		}
	}

	vars := make(map[string]string)
	for _, e := range entries {
		if e.Kind == "var" {
			vars[e.Key] = e.Value
		}
	}

	if materializeEphemeral {
		targetPlain := filepath.Join(filepath.Dir(envPath), ".env")
		if _, statErr := os.Lstat(targetPlain); statErr == nil {
			return 1, fmt.Errorf("refusing --materialize-ephemeral: %s already exists on disk", targetPlain)
		}
		plainBytes := []byte(SerializeDotEnv(entries, eol))
		f, oErr := os.OpenFile(targetPlain, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if oErr != nil {
			zeroByteSlice(plainBytes)
			return 1, fmt.Errorf("create ephemeral .env: %w", oErr)
		}
		_, wErr := f.Write(plainBytes)
		_ = f.Close()
		zeroByteSlice(plainBytes)
		if wErr != nil {
			_ = os.Remove(targetPlain)
			return 1, wErr
		}
		defer func() { _ = os.Remove(targetPlain) }()
	}

	cmd := exec.CommandContext(ctx, cmdArgs[0], cmdArgs[1:]...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = mergeEnvSlice(os.Environ(), vars)

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		for s := range sigCh {
			if cmd.Process != nil {
				_ = cmd.Process.Signal(s)
			}
		}
	}()
	runErr := cmd.Run()
	signal.Stop(sigCh)
	close(sigCh)
	for k := range vars {
		vars[k] = ""
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return exitErr.ExitCode(), runErr
		}
		return 1, runErr
	}
	return 0, nil
}

func mergeEnvSlice(base []string, overrides map[string]string) []string {
	idxByKey := make(map[string]int, len(base))
	out := make([]string, 0, len(base)+len(overrides))
	for _, entry := range base {
		if eq := strings.IndexByte(entry, '='); eq > 0 {
			idxByKey[entry[:eq]] = len(out)
		}
		out = append(out, entry)
	}
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		pair := k + "=" + overrides[k]
		if idx, ok := idxByKey[k]; ok {
			out[idx] = pair
		} else {
			out = append(out, pair)
		}
	}
	return out
}

// SealEnvToRecipients encrypts raw env bytes directly to one or more SSH/age public keys as an
// ASCII-armored block safe for Slack, email, or files (only the matching private key can open).
func SealEnvToRecipients(plaintext []byte, recipientSpecs []string) (string, []string, error) {
	recipients, labels, err := ParseRecipientStrings(recipientSpecs)
	if err != nil {
		return "", nil, err
	}
	var out bytes.Buffer
	armW := armor.NewWriter(&out)
	if hasSingleCompatibleAgeGroup(recipients) {
		w, err := age.Encrypt(armW, recipients...)
		if err != nil {
			return "", nil, err
		}
		if _, err := w.Write(plaintext); err != nil {
			return "", nil, err
		}
		if err := w.Close(); err != nil {
			return "", nil, err
		}
	} else {
		slotted, err := encryptBytesWithAgeSlots(plaintext, recipients)
		if err != nil {
			return "", nil, err
		}
		if _, err := armW.Write(slotted); err != nil {
			return "", nil, err
		}
	}
	if err := armW.Close(); err != nil {
		return "", nil, err
	}
	return out.String(), labels, nil
}

// OpenSealedEnv decrypts an armored or binary age payload using local SSH / vault identities.
func OpenSealedEnv(sealed []byte, passphrasePrompt func(string) ([]byte, error)) ([]byte, error) {
	ids, err := LoadLocalAgeIdentities(passphrasePrompt)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, errors.New("no local SSH or vault identity keys available to open sealed env")
	}
	raw := sealed
	if strings.Contains(string(sealed), armor.Header) {
		decoded, rErr := io.ReadAll(io.LimitReader(armor.NewReader(bytes.NewReader(sealed)), maxEnvFileBytes*2))
		if rErr != nil {
			return nil, fmt.Errorf("invalid armored sealed env: %w", rErr)
		}
		raw = decoded
	}
	plain, err := decryptBytesWithAgeSlots(raw, ids, maxEnvFileBytes)
	if err != nil {
		return nil, fmt.Errorf("cannot decrypt sealed env with local SSH/vault keys: %w", err)
	}
	return plain, nil
}

// InspectRepoEnvFiles lists valid non-symlink .env* and .env.gitm files in a verified .git repo,
// returning key names with masked values (`••••`) so UI previews never leak raw secret strings.
func InspectRepoEnvFiles(repoDir string) ([]EnvFileSummary, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var summaries []EnvFileSummary
	existing := make(map[string]bool)
	for _, ent := range entries {
		if !ent.IsDir() {
			existing[ent.Name()] = true
		}
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if low != ".env" && !strings.HasPrefix(low, ".env.") {
			continue
		}
		full := filepath.Join(root, name)
		info, fErr := EnsureRegularSafeFile(full, true)
		if fErr != nil || info == nil {
			continue
		}
		raw, rErr := os.ReadFile(full)
		if rErr != nil {
			continue
		}
		kind := "plaintext"
		if strings.HasSuffix(low, ".example") || strings.HasSuffix(low, ".sample") || strings.HasSuffix(low, ".template") {
			kind = "template"
		} else if strings.HasSuffix(low, ".gitm") && IsVerifiedEncryptedVaultContent(raw) {
			kind = "vault"
		} else if strings.HasSuffix(low, ".sealed") && strings.Contains(string(raw), armor.Header) {
			kind = "sealed"
		}
		gitIgnored := HiddenCmd("git", "-C", root, "check-ignore", "-q", name).Run() == nil

		sum := EnvFileSummary{
			Name:         name,
			Kind:         kind,
			GitIgnored:   gitIgnored,
			SizeBytes:    info.Size(),
			HasVaultMate: existing[name+".gitm"],
		}
		if kind != "sealed" {
			if parsed, _, pErr := ParseDotEnv(raw); pErr == nil {
				for _, e := range parsed {
					if e.Kind != "var" {
						continue
					}
					sum.VarCount++
					if e.Encrypted {
						sum.EncryptedCount++
					}
					var masked string
					if e.Value == "" {
						masked = "(empty)"
					} else if !e.Encrypted {
						masked = fmt.Sprintf("•••• (%d chars)", len(e.Value))
					} else {
						masked = "enc:v1:••••"
					}
					sum.Keys = append(sum.Keys, EnvKeyPreview{
						Key:         e.Key,
						MaskedValue: masked,
						Encrypted:   e.Encrypted,
					})
				}
			}
		}
		zeroByteSlice(raw)
		summaries = append(summaries, sum)
	}
	sort.Slice(summaries, func(i, j int) bool {
		return summaries[i].Name < summaries[j].Name
	})
	return summaries, nil
}

func ensureGitignoreHasEnvRules(repoDir string) bool {
	giPath := filepath.Join(repoDir, ".gitignore")
	if _, err := EnsureRegularSafeFile(giPath, false); err != nil {
		return false
	}
	data, _ := os.ReadFile(giPath)
	content := string(data)
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	have := make(map[string]bool)
	for _, l := range lines {
		have[strings.TrimSpace(l)] = true
	}
	needed := []string{".env", ".env.*", "!.env.example", "!.env.sample", "!.env.template", "!.env.gitm", "!.env.*.gitm", "!.env.sealed", "!.env.*.sealed"}
	var missing []string
	for _, rule := range needed {
		if !have[rule] {
			missing = append(missing, rule)
		}
	}
	if len(missing) == 0 {
		return false
	}
	var b strings.Builder
	b.WriteString(content)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		b.WriteByte('\n')
	}
	if !strings.Contains(content, "# GitMultiverse Env Protection") {
		b.WriteString("# GitMultiverse Env Protection\n")
	}
	for _, rule := range missing {
		b.WriteString(rule)
		b.WriteByte('\n')
	}
	return writePrivateFileAtomicWithMode(giPath, []byte(b.String()), 0644) == nil
}

func writePrivateFileAtomic(path string, data []byte) error {
	return writePrivateFileAtomicWithMode(path, data, 0600)
}

func writePrivateFileAtomicWithMode(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".gitm-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(path, mode)
}

func zeroByteSlice(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
