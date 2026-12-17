package services

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	"filippo.io/age"
	"filippo.io/age/agessh"
	"filippo.io/age/armor"
	"github.com/JahidGittu/Git-Multiverse/internal/config"
	pkgGit "github.com/JahidGittu/Git-Multiverse/pkg/git"
	"golang.org/x/crypto/ssh"
	"golang.org/x/term"
)

const (
	envVaultVersion3Header = "# GITM-VAULT-VER=3"
	envVaultVersion2Header = "# GITM-VAULT-VER=2"
	envVaultVersionHeader  = "# GITM-VAULT-VER=1"
	envVaultDEKPrefix      = "# GITM-DEK-AGE="
	envVaultRecipPrefix    = "# GITM-RECIPIENTS="
	envVaultRecipSpecPref  = "# GITM-RECIPIENT-SPECS="
	envVaultMetaPrefix     = "# GITM-META="
	envVaultFmtPrefix      = "# GITM-FMT="
	envVaultMACPrefix      = "# GITM-MAC="
	envEncValueV3Prefix    = "enc:v3:"
	envEncValueV2Prefix    = "enc:v2:"
	envEncValuePrefix      = "enc:v1:"
	envVaultBanner         = "# --- GitMultiverse Encrypted Vault (safe to commit to Git) ---"
	maxEnvFileBytes        = 2 * 1024 * 1024
	maxAgeDEKSlots         = 16
	maxAgeScryptSlots      = 1
)

// VaultObjectMetadata binds cryptographic vault identity, workspace/project scope,
// environment tier, policy version, secret version, key epoch, and ciphertext digest (ADR-008 / Sec 9.3).
type VaultObjectMetadata struct {
	SchemaVersion  string `json:"schemaVersion"`
	VaultID        string `json:"vaultId"`
	WorkspaceID    string `json:"workspaceId"`
	ProjectID      string `json:"projectId,omitempty"`
	EnvironmentID  string `json:"environmentId"`
	Classification string `json:"classification"` // development | staging | production
	PolicyVersion  int    `json:"policyVersion"`
	SecretVersion  uint64 `json:"secretVersion"`
	KeyEpoch       int    `json:"keyEpoch"`
	CipherDigest   string `json:"cipherDigest,omitempty"`
}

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
	Name               string          `json:"name"`
	Kind               string          `json:"kind"` // "plaintext", "vault", "sealed", "template"
	GitIgnored         bool            `json:"gitIgnored"`
	SizeBytes          int64           `json:"sizeBytes"`
	VarCount           int             `json:"varCount"`
	EncryptedCount     int             `json:"encryptedCount"`
	HasVaultMate       bool            `json:"hasVaultMate"`
	DriftFromPlaintext bool            `json:"driftFromPlaintext,omitempty"`
	Recipients         []string             `json:"recipients,omitempty"`
	CryptoMode         string               `json:"cryptoMode,omitempty"`
	VaultVersion       int                  `json:"vaultVersion,omitempty"`
	VaultMetadata      *VaultObjectMetadata `json:"vaultMetadata,omitempty"`
	Keys               []EnvKeyPreview      `json:"keys"`
}

// EnvLockOptions controls teammate recipient preservation, PQ defaults, rotation, and optional v3 metadata binding (R2/R9/ADR-008).
type EnvLockOptions struct {
	ExtraRecipients   []string
	RemoveRecipients  []string
	ReplaceRecipients bool
	IncludeLocal      bool
	AllowClassical    bool // R2: Opt-in to enroll local classical ~/.ssh/*.pub keys alongside PQ age1pq1...
	EnsureIgnore      bool
	Metadata          *VaultObjectMetadata
	PassphrasePrompt  func(string) ([]byte, error)
}

// EnvRunOptions controls RAM-only secret execution and dangerous env variable guards (R2).
type EnvRunOptions struct {
	MaterializeEphemeral bool
	AllowDangerous       bool // Must be explicitly true to inject LD_PRELOAD, NODE_OPTIONS, PATH, etc.
	PassphrasePrompt     func(string) ([]byte, error)
}

// EnvLockResult summarizes a `gitm env lock` or `rotate` operation.
type EnvLockResult struct {
	SourceFile        string               `json:"sourceFile"`
	VaultFile         string               `json:"vaultFile"`
	VarCount          int                  `json:"varCount"`
	RecipientCount    int                  `json:"recipientCount"`
	Recipients        []string             `json:"recipients"`
	CryptoMode        string               `json:"cryptoMode,omitempty"`
	VaultMetadata     *VaultObjectMetadata `json:"vaultMetadata,omitempty"`
	RemovedRecipients []string             `json:"removedRecipients,omitempty"`
	OffboardingNote   string               `json:"offboardingNote,omitempty"`
	GitignoreAdded    bool                 `json:"gitignoreAdded"`
}

// SSHRecipientCandidate represents an SSH public key fetched or selected for sealing secrets.
type SSHRecipientCandidate struct {
	Source      string `json:"source"`
	KeyType     string `json:"keyType"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"publicKey"`
}

// EnsureRegularSafeFile validates via os.Lstat that targetPath is a regular non-symlink file
// within the 2 MiB env size limit (preventing .env -> ~/.ssh/id_ed25519 symlink trap attacks).
func EnsureRegularSafeFile(targetPath string, mustExist bool) (os.FileInfo, error) {
	return EnsureRegularSafeFileWithLimit(targetPath, mustExist, maxEnvFileBytes)
}

// isOSSystemSymlink allows immutable OS-level root symlinks such as macOS's
// SIP-protected /var -> private/var, /tmp -> private/tmp, and /etc -> private/etc,
// while still strictly blocking all user-controlled symlink/junction ancestors.
func isOSSystemSymlink(dir string) bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	clean := filepath.Clean(dir)
	var expected string
	switch clean {
	case "/var":
		expected = "private/var"
	case "/tmp":
		expected = "private/tmp"
	case "/etc":
		expected = "private/etc"
	default:
		return false
	}
	target, err := os.Readlink(clean)
	if err != nil {
		return false
	}
	target = strings.TrimPrefix(filepath.Clean(target), "/")
	return target == expected
}

// EnsureRegularSafeFileWithLimit validates via os.Lstat that targetPath and all of its
// existing ancestors are non-symlink/junction paths and that targetPath is a regular file
// within maxBytes (when maxBytes > 0).
func EnsureRegularSafeFileWithLimit(targetPath string, mustExist bool, maxBytes int64) (os.FileInfo, error) {
	if strings.TrimSpace(targetPath) == "" {
		return nil, errors.New("file path is required")
	}
	clean := filepath.Clean(targetPath)
	// Walk ancestors up to root to catch symlink/junction parents cleanly.
	cur := filepath.Dir(clean)
	for {
		if pkgGit.IsSymlinkOrJunction(cur) && !isOSSystemSymlink(cur) {
			return nil, fmt.Errorf("refusing symlink/junction ancestor directory %s for %s", cur, clean)
		}
		next := filepath.Dir(cur)
		if next == cur || next == "" {
			break
		}
		cur = next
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
	if maxBytes > 0 && info.Size() > maxBytes {
		return nil, fmt.Errorf("file exceeds safe size limit (%d bytes): %s", maxBytes, clean)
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
			Encrypted:     strings.HasPrefix(val, envEncValueV2Prefix) || strings.HasPrefix(val, envEncValuePrefix),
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
	needsQuotes := strings.ContainsAny(val, " \t\r\n#\"'\\$`!") || strings.HasPrefix(val, envEncValueV2Prefix) || strings.HasPrefix(val, envEncValuePrefix)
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

// HasEncryptedVaultStructure returns true ONLY when bytes match structural encrypted vault headers
// (armored age payload OR `.env.gitm` VER=2/VER=1 markers with enc:v2:/enc:v1: values).
// Note: structural scan does NOT validate V2 HMAC integrity; call DecryptVaultEntries to verify authenticity.
func HasEncryptedVaultStructure(data []byte) bool {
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
	vaultVer := 0
	hasDEK := false
	hasMAC := false
	hasMeta := false
	varCount := 0
	for _, e := range entries {
		switch e.Kind {
		case "comment":
			t := strings.TrimSpace(e.RawLine)
			switch {
			case t == envVaultVersion3Header:
				vaultVer = 3
			case t == envVaultVersion2Header && vaultVer < 3:
				vaultVer = 2
			case t == envVaultVersionHeader && vaultVer == 0:
				vaultVer = 1
			}
			if strings.HasPrefix(t, envVaultDEKPrefix) {
				hasDEK = true
			}
			if strings.HasPrefix(t, envVaultMACPrefix) {
				hasMAC = true
			}
			if strings.HasPrefix(t, envVaultMetaPrefix) {
				hasMeta = true
			}
		case "var":
			varCount++
			switch vaultVer {
			case 3:
				if !strings.HasPrefix(e.Value, envEncValueV3Prefix) {
					return false
				}
			case 2:
				if !strings.HasPrefix(e.Value, envEncValueV2Prefix) {
					return false
				}
			default:
				if !strings.HasPrefix(e.Value, envEncValuePrefix) && !strings.HasPrefix(e.Value, envEncValueV2Prefix) {
					return false
				}
			}
		}
	}
	if vaultVer == 3 {
		return hasDEK && hasMAC && hasMeta && varCount > 0
	}
	if vaultVer == 2 {
		return hasDEK && hasMAC && varCount > 0
	}
	return vaultVer == 1 && hasDEK && varCount > 0
}

// HasEncryptedVaultStructureFile checks a regular file safely for encrypted vault structure headers.
func HasEncryptedVaultStructureFile(absPath string) bool {
	if _, err := EnsureRegularSafeFile(absPath, true); err != nil {
		return false
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return false
	}
	return HasEncryptedVaultStructure(data)
}

// Deprecated: use HasEncryptedVaultStructure (retained for internal/test callers).
func IsVerifiedEncryptedVaultContent(data []byte) bool {
	return HasEncryptedVaultStructure(data)
}

// Deprecated: use HasEncryptedVaultStructureFile (retained for internal/test callers).
func IsVerifiedEncryptedVaultFile(absPath string) bool {
	return HasEncryptedVaultStructureFile(absPath)
}

func envIdentityFilePath() (string, error) {
	return filepath.Join(config.Dir(), "env_vault_identity.key"), nil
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

// ExportLocalEnvIdentityRaw returns the raw PQ age private identity string if one exists on this machine
// (strictly for inclusion inside an encrypted disaster-recovery backup).
func ExportLocalEnvIdentityRaw() (string, error) {
	idPath, err := envIdentityFilePath()
	if err != nil {
		return "", err
	}
	if fi, lErr := EnsureRegularSafeFile(idPath, false); lErr != nil || fi == nil {
		return "", nil
	}
	id, err := EnsureLocalEnvIdentity()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// RestoreLocalEnvIdentityRaw validates a backed-up PQ age identity, re-seals it under the destination
// machine's OS-protected master key, and writes it atomically to env_vault_identity.key.
func RestoreLocalEnvIdentityRaw(rawIdentity string) error {
	trimmed := strings.TrimSpace(rawIdentity)
	if trimmed == "" {
		return nil
	}
	if _, err := age.ParseHybridIdentity(trimmed); err != nil {
		return fmt.Errorf("invalid backed-up env vault identity: %w", err)
	}
	idPath, err := envIdentityFilePath()
	if err != nil {
		return err
	}
	mk, err := GetOrCreateDeviceMasterKey()
	if err != nil {
		return err
	}
	encSvc, err := NewEncryptionService(mk)
	if err != nil {
		return err
	}
	sealed, err := encSvc.Encrypt(trimmed)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(idPath), 0700); err != nil {
		return err
	}
	return writePrivateFileAtomic(idPath, []byte(sealed))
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
	if len(scryptRecs) > maxAgeScryptSlots {
		return "", fmt.Errorf("too many passphrase (scrypt) slots: %d (max %d)", len(scryptRecs), maxAgeScryptSlots)
	}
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
	if len(slots) > maxAgeDEKSlots {
		return "", fmt.Errorf("too many age DEK slots: %d (max %d)", len(slots), maxAgeDEKSlots)
	}
	return strings.Join(slots, "|"), nil
}

func unwrapDEKWithAge(b64Blob string, identities []age.Identity) ([]byte, error) {
	rawSlots := strings.Split(strings.TrimSpace(b64Blob), "|")
	var slots []string
	for _, s := range rawSlots {
		if s = strings.TrimSpace(s); s != "" {
			slots = append(slots, s)
		}
	}
	// R2: Enforce strict DEK slot cap & scrypt slot cap to prevent CPU DoS on crafted vaults.
	if len(slots) > maxAgeDEKSlots {
		return nil, fmt.Errorf("refusing vault DEK envelope with %d slots (max %d)", len(slots), maxAgeDEKSlots)
	}
	scryptCount := 0
	decodedSlots := make([][]byte, 0, len(slots))
	for _, slot := range slots {
		raw, err := base64.StdEncoding.DecodeString(slot)
		if err != nil {
			return nil, fmt.Errorf("corrupted vault DEK envelope: %w", err)
		}
		if bytes.Contains(raw, []byte("\n-> scrypt ")) || bytes.HasPrefix(raw, []byte("age-encryption.org/v1\n-> scrypt ")) {
			scryptCount++
			if scryptCount > maxAgeScryptSlots {
				return nil, fmt.Errorf("refusing vault DEK envelope with >%d scrypt slot (CPU DoS protection)", maxAgeScryptSlots)
			}
		}
		decodedSlots = append(decodedSlots, raw)
	}

	var lastErr error
	for _, raw := range decodedSlots {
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

func deriveVaultKeyCommitHex(dek []byte) string {
	mac := hmac.New(sha256.New, dek)
	_, _ = mac.Write([]byte("gitm-env:v2:key-commit"))
	return hex.EncodeToString(mac.Sum(nil)[:16])
}

func normalizeVaultObjectMetadata(in *VaultObjectMetadata) *VaultObjectMetadata {
	if in == nil {
		return nil
	}
	cp := *in
	if strings.TrimSpace(cp.SchemaVersion) == "" {
		cp.SchemaVersion = "3.0"
	}
	cp.Classification = strings.ToLower(strings.TrimSpace(cp.Classification))
	if cp.Classification == "" {
		cp.Classification = "development"
	}
	cp.EnvironmentID = strings.TrimSpace(cp.EnvironmentID)
	if cp.EnvironmentID == "" {
		cp.EnvironmentID = cp.Classification
	}
	if cp.PolicyVersion <= 0 {
		cp.PolicyVersion = 1
	}
	if cp.SecretVersion == 0 {
		cp.SecretVersion = 1
	}
	if cp.KeyEpoch <= 0 {
		cp.KeyEpoch = 1
	}
	return &cp
}

func computeVaultMetadataCommitHex(meta *VaultObjectMetadata) string {
	norm := normalizeVaultObjectMetadata(meta)
	if norm == nil {
		return ""
	}
	norm.CipherDigest = "" // Excluded from per-value AAD so cipherDigest covers final encrypted values cleanly.
	b, err := json.Marshal(norm)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func computeVaultV3CipherDigest(wrappedDEK string, varEntries []EnvEntry) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00", wrappedDEK)
	for _, e := range varEntries {
		if e.Kind != "var" {
			continue
		}
		_, _ = fmt.Fprintf(h, "%t|%s=%s\x00", e.HasExport, e.Key, e.Value)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func encodeVaultMetaHeader(meta *VaultObjectMetadata) (string, error) {
	norm := normalizeVaultObjectMetadata(meta)
	if norm == nil {
		return "", errors.New("vault metadata is nil")
	}
	b, err := json.Marshal(norm)
	if err != nil {
		return "", err
	}
	return envVaultMetaPrefix + base64.StdEncoding.EncodeToString(b), nil
}

func decodeVaultMetaHeader(metaHeaderLine string) (*VaultObjectMetadata, error) {
	rawB64 := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(metaHeaderLine), envVaultMetaPrefix))
	if rawB64 == "" {
		return nil, errors.New("empty vault v3 metadata header")
	}
	b, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return nil, fmt.Errorf("decode vault v3 metadata: %w", err)
	}
	var meta VaultObjectMetadata
	if err := json.Unmarshal(b, &meta); err != nil {
		return nil, fmt.Errorf("parse vault v3 metadata: %w", err)
	}
	if strings.TrimSpace(meta.VaultID) == "" || strings.TrimSpace(meta.WorkspaceID) == "" {
		return nil, errors.New("vault v3 metadata missing required vaultId or workspaceId")
	}
	return normalizeVaultObjectMetadata(&meta), nil
}

// InspectVaultMetadataHeader parses scan-time unverified v3 vault metadata (explicitly unverified until unlock verifies MAC/AAD).
func InspectVaultMetadataHeader(vaultPath string) (*VaultObjectMetadata, int, error) {
	if _, err := EnsureRegularSafeFile(vaultPath, true); err != nil {
		return nil, 0, err
	}
	raw, err := os.ReadFile(vaultPath)
	if err != nil {
		return nil, 0, err
	}
	return inspectVaultMetadataFromRaw(raw)
}

func inspectVaultMetadataFromRaw(raw []byte) (*VaultObjectMetadata, int, error) {
	entries, _, err := ParseDotEnv(raw)
	if err != nil {
		return nil, 0, err
	}
	ver := 0
	var metaLine string
	for _, e := range entries {
		if e.Kind != "comment" {
			continue
		}
		t := strings.TrimSpace(e.RawLine)
		switch {
		case t == envVaultVersion3Header:
			ver = 3
		case t == envVaultVersion2Header && ver < 3:
			ver = 2
		case t == envVaultVersionHeader && ver == 0:
			ver = 1
		case strings.HasPrefix(t, envVaultMetaPrefix) && metaLine == "":
			metaLine = t
		}
	}
	if metaLine != "" {
		meta, err := decodeVaultMetaHeader(metaLine)
		return meta, ver, err
	}
	return nil, ver, nil
}

func computeVaultV2WholeFileMAC(dek []byte, wrappedDEK, recipSpecsLine, encFmtLine string, varEntries []EnvEntry) string {
	// Derive dedicated MAC subkey from DEK + wrappedDEK
	kdf := hmac.New(sha256.New, dek)
	_, _ = kdf.Write([]byte("gitm-env:v2:mac-key:"))
	_, _ = kdf.Write([]byte(wrappedDEK))
	macKey := kdf.Sum(nil)
	defer zeroByteSlice(macKey)

	m := hmac.New(sha256.New, macKey)
	_, _ = fmt.Fprintf(m, "%s\x00%s\x00%s\x00%s\x00", envVaultVersion2Header, wrappedDEK, strings.TrimSpace(recipSpecsLine), strings.TrimSpace(encFmtLine))
	for _, e := range varEntries {
		if e.Kind != "var" {
			continue
		}
		_, _ = fmt.Fprintf(m, "%t|%s=%s\x00", e.HasExport, e.Key, e.Value)
	}
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func computeVaultV3WholeFileMAC(dek []byte, wrappedDEK, recipSpecsLine, metaHeaderLine, encFmtLine string, varEntries []EnvEntry) string {
	kdf := hmac.New(sha256.New, dek)
	_, _ = kdf.Write([]byte("gitm-env:v3:mac-key:"))
	_, _ = kdf.Write([]byte(wrappedDEK))
	macKey := kdf.Sum(nil)
	defer zeroByteSlice(macKey)

	m := hmac.New(sha256.New, macKey)
	_, _ = fmt.Fprintf(m, "%s\x00%s\x00%s\x00%s\x00%s\x00",
		envVaultVersion3Header, wrappedDEK, strings.TrimSpace(recipSpecsLine), strings.TrimSpace(metaHeaderLine), strings.TrimSpace(encFmtLine))
	for _, e := range varEntries {
		if e.Kind != "var" {
			continue
		}
		_, _ = fmt.Fprintf(m, "%t|%s=%s\x00", e.HasExport, e.Key, e.Value)
	}
	return base64.StdEncoding.EncodeToString(m.Sum(nil))
}

func encryptVaultValue(dek []byte, keyName, plaintext string) (string, error) {
	return encryptVaultValueWithMeta(dek, keyName, plaintext, "")
}

func encryptVaultValueWithMeta(dek []byte, keyName, plaintext, metaCommit string) (string, error) {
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
	if metaCommit != "" {
		aad := []byte("gitm-env:v3:" + keyName + ":" + deriveVaultKeyCommitHex(dek) + ":" + metaCommit)
		sealed := gcm.Seal(nonce, nonce, []byte(plaintext), aad)
		return envEncValueV3Prefix + base64.StdEncoding.EncodeToString(sealed), nil
	}
	aad := []byte("gitm-env:v2:" + keyName + ":" + deriveVaultKeyCommitHex(dek))
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), aad)
	return envEncValueV2Prefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// decryptVaultValue strictly requires encrypted ciphertext (enc:v2: or legacy enc:v1:).
func decryptVaultValue(dek []byte, keyName, encVal string) (string, error) {
	return decryptVaultValueWithAAD(dek, keyName, encVal, "")
}

func decryptVaultValueWithAAD(dek []byte, keyName, encVal, metaCommit string) (string, error) {
	var raw []byte
	var aad []byte
	var err error
	switch {
	case strings.HasPrefix(encVal, envEncValueV3Prefix):
		if metaCommit == "" {
			return "", fmt.Errorf("missing v3 metadata commitment to decrypt %s", keyName)
		}
		raw, err = base64.StdEncoding.DecodeString(strings.TrimPrefix(encVal, envEncValueV3Prefix))
		if err != nil {
			return "", fmt.Errorf("decode encrypted v3 value for %s: %w", keyName, err)
		}
		aad = []byte("gitm-env:v3:" + keyName + ":" + deriveVaultKeyCommitHex(dek) + ":" + metaCommit)
	case strings.HasPrefix(encVal, envEncValueV2Prefix):
		raw, err = base64.StdEncoding.DecodeString(strings.TrimPrefix(encVal, envEncValueV2Prefix))
		if err != nil {
			return "", fmt.Errorf("decode encrypted v2 value for %s: %w", keyName, err)
		}
		aad = []byte("gitm-env:v2:" + keyName + ":" + deriveVaultKeyCommitHex(dek))
	case strings.HasPrefix(encVal, envEncValuePrefix):
		raw, err = base64.StdEncoding.DecodeString(strings.TrimPrefix(encVal, envEncValuePrefix))
		if err != nil {
			return "", fmt.Errorf("decode encrypted v1 value for %s: %w", keyName, err)
		}
		aad = []byte("gitm-env:" + keyName)
	default:
		return "", fmt.Errorf("refusing unencrypted/tampered value for %s inside encrypted vault", keyName)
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
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], aad)
	if err != nil {
		return "", fmt.Errorf("decrypt %s (key mismatch or tampered value/metadata): %w", keyName, err)
	}
	return string(plain), nil
}

// LockEnvFile encrypts a plaintext .env file into a diff-readable .env.gitm vault safely,
// preserving existing vault recipients by default and adding plaintext .env* ignores to .gitignore.
func LockEnvFile(repoDir, srcEnvPath, outVaultPath string, extraRecipientSpecs []string, ensureIgnore bool) (*EnvLockResult, error) {
	return LockEnvFileWithOptions(repoDir, srcEnvPath, outVaultPath, EnvLockOptions{
		ExtraRecipients: extraRecipientSpecs,
		IncludeLocal:    true,
		EnsureIgnore:    ensureIgnore,
	})
}

func isGitmVaultMetaComment(rawLine string) bool {
	t := strings.TrimSpace(rawLine)
	return t == envVaultBanner ||
		t == envVaultVersion3Header ||
		t == envVaultVersion2Header ||
		t == envVaultVersionHeader ||
		strings.HasPrefix(t, envVaultDEKPrefix) ||
		strings.HasPrefix(t, envVaultRecipPrefix) ||
		strings.HasPrefix(t, envVaultRecipSpecPref) ||
		strings.HasPrefix(t, envVaultMetaPrefix) ||
		strings.HasPrefix(t, envVaultFmtPrefix) ||
		strings.HasPrefix(t, envVaultMACPrefix)
}

func validateDotEnvSourceFile(absSrc string) error {
	base := strings.ToLower(filepath.Base(absSrc))
	if base == ".env" || strings.HasPrefix(base, ".env.") || strings.HasSuffix(base, ".env") {
		return nil
	}
	ext := strings.ToLower(filepath.Ext(base))
	nonDotEnv := map[string]bool{
		".tfvars": true, ".tfstate": true, ".json": true, ".yaml": true, ".yml": true,
		".toml": true, ".xml": true, ".pem": true, ".key": true, ".p12": true,
		".pfx": true, ".p8": true, ".jks": true, ".keystore": true, ".ini": true,
	}
	if nonDotEnv[ext] {
		return fmt.Errorf("%s is not a dotenv file (%s syntax is not compatible with per-key encryption); use opaque whole-file encryption instead: gitm env seal %s --to <recipient>", filepath.Base(absSrc), ext, filepath.Base(absSrc))
	}
	return nil
}

type envFormatMeta struct {
	SnapshotSig   string `json:"sig"`
	ExactBytesB64 string `json:"raw"`
}

func computeCanonicalEntriesSig(entries []EnvEntry) string {
	h := sha256.New()
	for _, e := range entries {
		if e.Kind == "comment" && isGitmVaultMetaComment(e.RawLine) {
			continue
		}
		_, _ = fmt.Fprintf(h, "%s|%t|%s|%s|%s|%s\x00", e.Kind, e.HasExport, e.Key, e.Value, e.InlineComment, e.RawLine)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func encodeRecipientSpecsHeader(specs []string) string {
	b, err := json.Marshal(specs)
	if err != nil {
		return ""
	}
	return envVaultRecipSpecPref + base64.StdEncoding.EncodeToString(b)
}

// ReadVaultRecipientSpecs extracts canonical public recipient specs stored in an existing .env.gitm header.
func ReadVaultRecipientSpecs(vaultPath string) ([]string, []string) {
	if _, err := EnsureRegularSafeFile(vaultPath, true); err != nil {
		return nil, nil
	}
	raw, err := os.ReadFile(vaultPath)
	if err != nil {
		return nil, nil
	}
	return extractRecipientHeadersFromRaw(raw)
}

func extractRecipientHeadersFromRaw(raw []byte) (specs []string, labels []string) {
	entries, _, err := ParseDotEnv(raw)
	if err != nil {
		return nil, nil
	}
	for _, e := range entries {
		if e.Kind != "comment" {
			continue
		}
		t := strings.TrimSpace(e.RawLine)
		if strings.HasPrefix(t, envVaultRecipSpecPref) {
			enc := strings.TrimSpace(strings.TrimPrefix(t, envVaultRecipSpecPref))
			if b, dErr := base64.StdEncoding.DecodeString(enc); dErr == nil {
				var parsed []string
				if json.Unmarshal(b, &parsed) == nil {
					specs = parsed
				}
			}
		} else if strings.HasPrefix(t, envVaultRecipPrefix) {
			lblStr := strings.TrimSpace(strings.TrimPrefix(t, envVaultRecipPrefix))
			for _, part := range strings.Split(lblStr, ",") {
				if p := strings.TrimSpace(part); p != "" {
					labels = append(labels, p)
				}
			}
		}
	}
	return specs, labels
}

// classifyVaultCryptoMode reports the weakest recognized recipient mode in a vault.
// A single non-PQ recipient can recover the same DEK as a hybrid recipient, so
// mixed recipient sets must never be described as PQ-only.
func classifyVaultCryptoMode(specs []string) string {
	if len(specs) == 0 {
		return "unknown"
	}
	recipients, _, err := ParseRecipientStrings(specs)
	if err != nil {
		return "unknown"
	}
	pqRecs, standardRecs, scryptRecs := partitionAgeRecipients(recipients)
	nonPQCount := len(standardRecs) + len(scryptRecs)
	switch {
	case len(pqRecs) > 0 && nonPQCount == 0:
		return "pq-only"
	case len(pqRecs) > 0:
		return "mixed-pq-non-pq"
	case nonPQCount > 0:
		return "non-pq-only"
	default:
		return "unknown"
	}
}

func mergeAndFilterRecipients(existingSpecs, localSpecs, extraSpecs, removeFilters []string, replaceExisting bool) (finalSpecs []string, removedLabels []string) {
	seen := make(map[string]bool)
	addSpec := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		finalSpecs = append(finalSpecs, s)
	}

	if !replaceExisting {
		for _, s := range existingSpecs {
			addSpec(s)
		}
	}
	for _, s := range localSpecs {
		addSpec(s)
	}
	for _, s := range extraSpecs {
		addSpec(s)
	}

	if len(removeFilters) > 0 {
		var kept []string
		for _, spec := range finalSpecs {
			_, lbls, _ := ParseRecipientStrings([]string{spec})
			label := spec
			if len(lbls) > 0 {
				label = lbls[0]
			}
			shouldRemove := false
			for _, f := range removeFilters {
				f = strings.TrimSpace(f)
				if f == "" {
					continue
				}
				if strings.EqualFold(spec, f) || strings.EqualFold(label, f) ||
					strings.Contains(strings.ToLower(spec), strings.ToLower(f)) ||
					strings.Contains(strings.ToLower(label), strings.ToLower(f)) {
					shouldRemove = true
					break
				}
			}
			if shouldRemove {
				removedLabels = append(removedLabels, label)
			} else {
				kept = append(kept, spec)
			}
		}
		finalSpecs = kept
	}

	if replaceExisting && len(existingSpecs) > 0 {
		keptSet := make(map[string]bool, len(finalSpecs))
		for _, s := range finalSpecs {
			keptSet[s] = true
		}
		for _, oldSpec := range existingSpecs {
			if !keptSet[oldSpec] {
				_, lbls, _ := ParseRecipientStrings([]string{oldSpec})
				if len(lbls) > 0 {
					removedLabels = append(removedLabels, lbls[0])
				} else {
					removedLabels = append(removedLabels, oldSpec)
				}
			}
		}
	}
	return finalSpecs, removedLabels
}

// LockEnvFileWithOptions encrypts a plaintext .env file into a diff-readable .env.gitm vault safely,
// preserving existing vault recipients unless --remove or --replace-recipients is specified, and
// preserving byte-identical round-trip fidelity (BOM, EOL, quote style, multiline PEMs).
func LockEnvFileWithOptions(repoDir, srcEnvPath, outVaultPath string, opts EnvLockOptions) (*EnvLockResult, error) {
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
	if err := validateDotEnvSourceFile(absSrc); err != nil {
		return nil, err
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

	var localSpecs []string
	if opts.IncludeLocal {
		localID, lErr := EnsureLocalEnvIdentity()
		if lErr != nil {
			return nil, lErr
		}
		// R2: Post-quantum age1pq1... ONLY by default; classical ~/.ssh/*.pub keys are NOT auto-enrolled unless AllowClassical is set.
		localSpecs = append(localSpecs, localID.Recipient().String())
		if opts.AllowClassical {
			for _, pub := range DefaultLocalSSHPublicKeys() {
				localSpecs = append(localSpecs, pub.PublicKey)
			}
		}
	}

	existingSpecs, _ := ReadVaultRecipientSpecs(outVaultPath)
	specs, removedLabels := mergeAndFilterRecipients(existingSpecs, localSpecs, opts.ExtraRecipients, opts.RemoveRecipients, opts.ReplaceRecipients)
	if len(specs) == 0 {
		return nil, errors.New("cannot lock vault with zero remaining recipients")
	}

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

	meta := normalizeVaultObjectMetadata(opts.Metadata)
	metaCommit := computeVaultMetadataCommitHex(meta)

	// Capture encrypted round-trip formatting envelope so `unlock` reproduces exact original bytes
	// (UTF-8 BOM, mixed EOL, quote styles, empty assignments, multiline PEMs) without leaking plaintext.
	fmtMeta := envFormatMeta{
		SnapshotSig:   computeCanonicalEntriesSig(entries),
		ExactBytesB64: base64.StdEncoding.EncodeToString(raw),
	}
	fmtMetaJSON, _ := json.Marshal(fmtMeta)
	encFmtLine, err := encryptVaultValueWithMeta(dek, "__gitm_fmt__", string(fmtMetaJSON), metaCommit)
	zeroByteSlice(fmtMetaJSON)
	if err != nil {
		return nil, err
	}

	recipSpecsLine := encodeRecipientSpecsHeader(specs)
	var bodyEntries []EnvEntry
	varCount := 0
	for _, e := range entries {
		if e.Kind == "comment" {
			if isGitmVaultMetaComment(e.RawLine) {
				continue
			}
			bodyEntries = append(bodyEntries, e)
			continue
		}
		if e.Kind != "var" {
			bodyEntries = append(bodyEntries, e)
			continue
		}
		plainVal := e.Value
		if e.Encrypted {
			bodyEntries = append(bodyEntries, e)
			varCount++
			continue
		}
		encVal, cErr := encryptVaultValueWithMeta(dek, e.Key, plainVal, metaCommit)
		if cErr != nil {
			return nil, cErr
		}
		e.Value = encVal
		e.Encrypted = true
		bodyEntries = append(bodyEntries, e)
		varCount++
	}
	if varCount == 0 {
		return nil, fmt.Errorf("no variables found in %s", filepath.Base(absSrc))
	}

	var outEntries []EnvEntry
	if meta != nil {
		meta.CipherDigest = computeVaultV3CipherDigest(wrappedDEK, bodyEntries)
		metaHeaderLine, mErr := encodeVaultMetaHeader(meta)
		if mErr != nil {
			return nil, mErr
		}
		fileMAC := computeVaultV3WholeFileMAC(dek, wrappedDEK, recipSpecsLine, metaHeaderLine, envVaultFmtPrefix+encFmtLine, bodyEntries)
		outEntries = []EnvEntry{
			{Kind: "comment", RawLine: envVaultBanner},
			{Kind: "comment", RawLine: envVaultVersion3Header},
			{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
			{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
			{Kind: "comment", RawLine: recipSpecsLine},
			{Kind: "comment", RawLine: metaHeaderLine},
			{Kind: "comment", RawLine: envVaultFmtPrefix + encFmtLine},
			{Kind: "comment", RawLine: envVaultMACPrefix + fileMAC},
		}
	} else {
		fileMAC := computeVaultV2WholeFileMAC(dek, wrappedDEK, recipSpecsLine, envVaultFmtPrefix+encFmtLine, bodyEntries)
		outEntries = []EnvEntry{
			{Kind: "comment", RawLine: envVaultBanner},
			{Kind: "comment", RawLine: envVaultVersion2Header},
			{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
			{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
			{Kind: "comment", RawLine: recipSpecsLine},
			{Kind: "comment", RawLine: envVaultFmtPrefix + encFmtLine},
			{Kind: "comment", RawLine: envVaultMACPrefix + fileMAC},
		}
	}
	outEntries = append(outEntries, bodyEntries...)

	serialized := SerializeDotEnv(outEntries, eol)
	if wErr := writePrivateFileAtomic(outVaultPath, []byte(serialized)); wErr != nil {
		return nil, wErr
	}

	giAdded := false
	if opts.EnsureIgnore && strings.TrimSpace(repoDir) != "" && pkgGit.IsValidGitWorktree(repoDir) {
		giAdded = ensureGitignoreHasEnvRules(repoDir)
	}

	return &EnvLockResult{
		SourceFile:        absSrc,
		VaultFile:         outVaultPath,
		VarCount:          varCount,
		RecipientCount:    len(recipients),
		Recipients:        labels,
		CryptoMode:        classifyVaultCryptoMode(specs),
		VaultMetadata:     meta,
		RemovedRecipients: removedLabels,
		GitignoreAdded:    giAdded,
	}, nil
}

// DecryptVaultEntries decrypts an encrypted .env.gitm file into memory entries + EOL.
func DecryptVaultEntries(vaultPath string, passphrasePrompt func(string) ([]byte, error)) ([]EnvEntry, string, []byte, error) {
	entries, eol, dek, _, err := decryptVaultEntriesWithFormat(vaultPath, passphrasePrompt)
	return entries, eol, dek, err
}

func decryptVaultEntriesWithFormat(vaultPath string, passphrasePrompt func(string) ([]byte, error)) ([]EnvEntry, string, []byte, *envFormatMeta, error) {
	if _, err := EnsureRegularSafeFile(vaultPath, true); err != nil {
		return nil, "\n", nil, nil, err
	}
	raw, err := os.ReadFile(vaultPath)
	if err != nil {
		return nil, "\n", nil, nil, err
	}
	entries, eol, err := ParseDotEnv(raw)
	if err != nil {
		return nil, eol, nil, nil, err
	}
	vaultVer := 0
	wrappedDEK := ""
	recipSpecsLine := ""
	metaHeaderLine := ""
	encFmtLine := ""
	encFmt := ""
	fileMAC := ""
	for _, e := range entries {
		if e.Kind == "comment" {
			t := strings.TrimSpace(e.RawLine)
			switch {
			case t == envVaultVersion3Header:
				vaultVer = 3
			case t == envVaultVersion2Header && vaultVer < 3:
				vaultVer = 2
			case t == envVaultVersionHeader && vaultVer == 0:
				vaultVer = 1
			case strings.HasPrefix(t, envVaultDEKPrefix) && wrappedDEK == "":
				wrappedDEK = strings.TrimPrefix(t, envVaultDEKPrefix)
			case strings.HasPrefix(t, envVaultRecipSpecPref) && recipSpecsLine == "":
				recipSpecsLine = t
			case strings.HasPrefix(t, envVaultMetaPrefix) && metaHeaderLine == "":
				metaHeaderLine = t
			case strings.HasPrefix(t, envVaultFmtPrefix) && encFmt == "":
				encFmtLine = t
				encFmt = strings.TrimPrefix(t, envVaultFmtPrefix)
			case strings.HasPrefix(t, envVaultMACPrefix) && fileMAC == "":
				fileMAC = strings.TrimSpace(strings.TrimPrefix(t, envVaultMACPrefix))
			}
		}
	}
	if wrappedDEK == "" {
		return nil, eol, nil, nil, fmt.Errorf("%s is not a valid GitMultiverse encrypted vault (missing DEK header)", filepath.Base(vaultPath))
	}

	ids, err := LoadLocalAgeIdentities(passphrasePrompt)
	if err != nil {
		return nil, eol, nil, nil, err
	}
	dek, err := unwrapDEKWithAge(wrappedDEK, ids)
	if err != nil {
		return nil, eol, nil, nil, err
	}

	// Verify whole-file integrity MAC & metadata commitment BEFORE decrypting any entries in VER=2/3 vaults.
	metaCommit := ""
	switch vaultVer {
	case 3:
		if fileMAC == "" || metaHeaderLine == "" {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s failed integrity check: missing required v3 metadata or MAC header", filepath.Base(vaultPath))
		}
		parsedMeta, mErr := decodeVaultMetaHeader(metaHeaderLine)
		if mErr != nil {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s invalid v3 metadata header: %w", filepath.Base(vaultPath), mErr)
		}
		expectedCipherDigest := computeVaultV3CipherDigest(wrappedDEK, entries)
		if parsedMeta.CipherDigest == "" || !hmac.Equal([]byte(parsedMeta.CipherDigest), []byte(expectedCipherDigest)) {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s failed ciphertext digest check (tampered ciphertext or metadata)", filepath.Base(vaultPath))
		}
		expectedMAC := computeVaultV3WholeFileMAC(dek, wrappedDEK, recipSpecsLine, metaHeaderLine, encFmtLine, entries)
		gotMACBytes, bErr1 := base64.StdEncoding.DecodeString(fileMAC)
		wantMACBytes, bErr2 := base64.StdEncoding.DecodeString(expectedMAC)
		if bErr1 != nil || bErr2 != nil || !hmac.Equal(gotMACBytes, wantMACBytes) {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s failed v3 whole-file MAC verification (tampered metadata, ciphertext, or header detected)", filepath.Base(vaultPath))
		}
		metaCommit = computeVaultMetadataCommitHex(parsedMeta)
	case 2:
		if fileMAC == "" {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s failed integrity check: missing required %s header", filepath.Base(vaultPath), envVaultMACPrefix)
		}
		expectedMAC := computeVaultV2WholeFileMAC(dek, wrappedDEK, recipSpecsLine, encFmtLine, entries)
		gotMACBytes, bErr1 := base64.StdEncoding.DecodeString(fileMAC)
		wantMACBytes, bErr2 := base64.StdEncoding.DecodeString(expectedMAC)
		if bErr1 != nil || bErr2 != nil || !hmac.Equal(gotMACBytes, wantMACBytes) {
			zeroByteSlice(dek)
			return nil, eol, nil, nil, fmt.Errorf("%s failed whole-file MAC verification (tampered, truncated, reordered, or injected line detected)", filepath.Base(vaultPath))
		}
	}

	var fmtMeta *envFormatMeta
	if encFmt != "" {
		if decFmt, fErr := decryptVaultValueWithAAD(dek, "__gitm_fmt__", encFmt, metaCommit); fErr == nil {
			var parsedMeta envFormatMeta
			if json.Unmarshal([]byte(decFmt), &parsedMeta) == nil && parsedMeta.ExactBytesB64 != "" {
				fmtMeta = &parsedMeta
			}
		}
	}

	decrypted := make([]EnvEntry, 0, len(entries))
	for _, e := range entries {
		if e.Kind == "comment" && isGitmVaultMetaComment(e.RawLine) {
			continue
		}
		if e.Kind == "var" {
			// Strictly reject unencrypted or format-downgraded values inside v2/v3 vaults.
			if vaultVer == 3 && !strings.HasPrefix(e.Value, envEncValueV3Prefix) {
				zeroByteSlice(dek)
				return nil, eol, nil, nil, fmt.Errorf("refusing unencrypted or downgraded variable %q inside v3 vault %s", e.Key, filepath.Base(vaultPath))
			}
			if vaultVer == 2 && !strings.HasPrefix(e.Value, envEncValueV2Prefix) {
				zeroByteSlice(dek)
				return nil, eol, nil, nil, fmt.Errorf("refusing unencrypted or downgraded variable %q inside v2 vault %s", e.Key, filepath.Base(vaultPath))
			}
			plain, dErr := decryptVaultValueWithAAD(dek, e.Key, e.Value, metaCommit)
			if dErr != nil {
				zeroByteSlice(dek)
				return nil, eol, nil, nil, dErr
			}
			e.Value = plain
			e.Encrypted = false
		}
		decrypted = append(decrypted, e)
	}
	return decrypted, eol, dek, fmtMeta, nil
}

// UnlockEnvFile materializes a .env.gitm vault back to plaintext .env (0600, symlink-safe),
// restoring exact byte-identical formatting (BOM, EOL, quote styles, multiline PEMs) when unchanged.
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

	entries, eol, dek, fmtMeta, err := decryptVaultEntriesWithFormat(vaultPath, passphrasePrompt)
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
	var outBytes []byte
	if fmtMeta != nil && fmtMeta.SnapshotSig == computeCanonicalEntriesSig(entries) {
		if exact, bErr := base64.StdEncoding.DecodeString(fmtMeta.ExactBytesB64); bErr == nil {
			outBytes = exact
		}
	}
	if len(outBytes) == 0 {
		outBytes = []byte(SerializeDotEnv(entries, eol))
	}
	if err := writePrivateFileAtomic(outPlainPath, outBytes); err != nil {
		zeroByteSlice(outBytes)
		return "", 0, err
	}
	zeroByteSlice(outBytes)
	return outPlainPath, count, nil
}

// RotateEnvFile replaces the DEK in .env.gitm with a fresh random DEK while preserving existing recipients by default.
func RotateEnvFile(repoDir, vaultPath string, recipientSpecs []string, includeLocalMachine bool, passphrasePrompt func(string) ([]byte, error)) (*EnvLockResult, error) {
	return RotateEnvFileWithOptions(repoDir, vaultPath, EnvLockOptions{
		ExtraRecipients:  recipientSpecs,
		IncludeLocal:     includeLocalMachine,
		PassphrasePrompt: passphrasePrompt,
	})
}

// RotateEnvFileWithOptions rotates the DEK and updates authorized recipients in .env.gitm.
// Existing recipients are preserved unless RemoveRecipients or ReplaceRecipients is explicitly set.
// If the existing vault uses VER=3 metadata binding and opts.Metadata is nil, SecretVersion is bumped automatically.
func RotateEnvFileWithOptions(repoDir, vaultPath string, opts EnvLockOptions) (*EnvLockResult, error) {
	existingSpecs, _ := ReadVaultRecipientSpecs(vaultPath)
	existingMeta, existingVer, _ := InspectVaultMetadataHeader(vaultPath)
	entries, eol, oldDEK, fmtMeta, err := decryptVaultEntriesWithFormat(vaultPath, opts.PassphrasePrompt)
	if err != nil {
		return nil, err
	}
	zeroByteSlice(oldDEK)

	meta := normalizeVaultObjectMetadata(opts.Metadata)
	if meta == nil && existingVer == 3 && existingMeta != nil {
		cp := *existingMeta
		cp.SecretVersion++
		if len(opts.RemoveRecipients) > 0 || opts.ReplaceRecipients {
			cp.KeyEpoch++
		}
		meta = normalizeVaultObjectMetadata(&cp)
	}
	metaCommit := computeVaultMetadataCommitHex(meta)

	var localSpecs []string
	if opts.IncludeLocal {
		if localID, lErr := EnsureLocalEnvIdentity(); lErr == nil && localID != nil {
			localSpecs = append(localSpecs, localID.Recipient().String())
		}
		if opts.AllowClassical {
			for _, pub := range DefaultLocalSSHPublicKeys() {
				localSpecs = append(localSpecs, pub.PublicKey)
			}
		}
	}

	specs, removedLabels := mergeAndFilterRecipients(existingSpecs, localSpecs, opts.ExtraRecipients, opts.RemoveRecipients, opts.ReplaceRecipients)
	if len(specs) == 0 {
		return nil, errors.New("cannot rotate vault with zero remaining recipients")
	}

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

	recipSpecsLine := encodeRecipientSpecsHeader(specs)
	encFmtLine := ""
	if fmtMeta != nil {
		if fmtJSON, mErr := json.Marshal(fmtMeta); mErr == nil {
			if encFmt, eErr := encryptVaultValueWithMeta(newDEK, "__gitm_fmt__", string(fmtJSON), metaCommit); eErr == nil {
				encFmtLine = envVaultFmtPrefix + encFmt
			}
			zeroByteSlice(fmtJSON)
		}
	}
	var bodyEntries []EnvEntry
	varCount := 0
	for _, e := range entries {
		if e.Kind == "var" {
			encVal, cErr := encryptVaultValueWithMeta(newDEK, e.Key, e.Value, metaCommit)
			if cErr != nil {
				return nil, cErr
			}
			e.Value = encVal
			e.Encrypted = true
			varCount++
		}
		bodyEntries = append(bodyEntries, e)
	}
	var outEntries []EnvEntry
	if meta != nil {
		meta.CipherDigest = computeVaultV3CipherDigest(wrappedDEK, bodyEntries)
		metaHeaderLine, mErr := encodeVaultMetaHeader(meta)
		if mErr != nil {
			return nil, mErr
		}
		fileMAC := computeVaultV3WholeFileMAC(newDEK, wrappedDEK, recipSpecsLine, metaHeaderLine, encFmtLine, bodyEntries)
		outEntries = []EnvEntry{
			{Kind: "comment", RawLine: envVaultBanner},
			{Kind: "comment", RawLine: envVaultVersion3Header},
			{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
			{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
			{Kind: "comment", RawLine: recipSpecsLine},
			{Kind: "comment", RawLine: metaHeaderLine},
		}
		if encFmtLine != "" {
			outEntries = append(outEntries, EnvEntry{Kind: "comment", RawLine: encFmtLine})
		}
		outEntries = append(outEntries, EnvEntry{Kind: "comment", RawLine: envVaultMACPrefix + fileMAC})
	} else {
		fileMAC := computeVaultV2WholeFileMAC(newDEK, wrappedDEK, recipSpecsLine, encFmtLine, bodyEntries)
		outEntries = []EnvEntry{
			{Kind: "comment", RawLine: envVaultBanner},
			{Kind: "comment", RawLine: envVaultVersion2Header},
			{Kind: "comment", RawLine: envVaultDEKPrefix + wrappedDEK},
			{Kind: "comment", RawLine: envVaultRecipPrefix + strings.Join(labels, ", ")},
			{Kind: "comment", RawLine: recipSpecsLine},
		}
		if encFmtLine != "" {
			outEntries = append(outEntries, EnvEntry{Kind: "comment", RawLine: encFmtLine})
		}
		outEntries = append(outEntries, EnvEntry{Kind: "comment", RawLine: envVaultMACPrefix + fileMAC})
	}
	outEntries = append(outEntries, bodyEntries...)

	if err := writePrivateFileAtomic(vaultPath, []byte(SerializeDotEnv(outEntries, eol))); err != nil {
		return nil, err
	}
	offboardNote := ""
	if len(removedLabels) > 0 || opts.ReplaceRecipients {
		offboardNote = "DEK rotated for future versions. Plaintext or previously unlocked copies cannot be remotely erased; rotate upstream API keys/passwords."
	}
	return &EnvLockResult{
		SourceFile:        vaultPath,
		VaultFile:         vaultPath,
		VarCount:          varCount,
		RecipientCount:    len(recipients),
		Recipients:        labels,
		CryptoMode:        classifyVaultCryptoMode(specs),
		VaultMetadata:     meta,
		RemovedRecipients: removedLabels,
		OffboardingNote:   offboardNote,
	}, nil
}

func isDangerousInjectedEnvKey(key string) bool {
	k := strings.ToUpper(strings.TrimSpace(key))
	if strings.HasPrefix(k, "DYLD_") {
		return true
	}
	switch k {
	case "LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "NODE_OPTIONS", "PYTHONPATH",
		"PYTHONSTARTUP", "RUBYOPT", "PERL5OPT", "BASH_ENV", "ENV", "IFS",
		"GIT_SSH_COMMAND", "GIT_EXEC_PATH", "PATH", "COMSPEC", "PATHEXT":
		return true
	}
	return false
}

// RunWithVaultEnv loads secrets from vaultPath (or safe regular .env), injects them into cmd's
// environment strictly in RAM, blocking dangerous execution-hijacking variables unless AllowDangerous is set.
func RunWithVaultEnv(ctx context.Context, envPath string, cmdArgs []string, materializeEphemeral bool, passphrasePrompt func(string) ([]byte, error)) (int, error) {
	return RunWithVaultEnvWithOptions(ctx, envPath, cmdArgs, EnvRunOptions{
		MaterializeEphemeral: materializeEphemeral,
		PassphrasePrompt:     passphrasePrompt,
	})
}

// RunWithVaultEnvWithOptions executes cmdArgs with decrypted secrets in RAM and full R2 tamper/dangerous-var guards.
func RunWithVaultEnvWithOptions(ctx context.Context, envPath string, cmdArgs []string, opts EnvRunOptions) (int, error) {
	if len(cmdArgs) == 0 {
		return 1, errors.New("command is required after `--` (e.g., gitm env run -- npm run dev)")
	}
	if _, err := EnsureRegularSafeFile(envPath, true); err != nil {
		return 1, err
	}

	rawPeek, rErr := os.ReadFile(envPath)
	if rErr != nil {
		return 1, rErr
	}
	isVaultFile := strings.HasSuffix(strings.ToLower(envPath), ".gitm") ||
		bytes.Contains(rawPeek, []byte("GITM-VAULT-VER=")) ||
		bytes.Contains(rawPeek, []byte(envVaultDEKPrefix))
	zeroByteSlice(rawPeek)

	var entries []EnvEntry
	var eol string
	var err error
	if isVaultFile {
		// R2: NEVER fall back to plaintext parsing on a .gitm or vault-header file; tampering must fail closed!
		var dek []byte
		entries, eol, dek, err = DecryptVaultEntries(envPath, opts.PassphrasePrompt)
		if err != nil {
			return 1, err
		}
		zeroByteSlice(dek)
	} else {
		raw, pErr := os.ReadFile(envPath)
		if pErr != nil {
			return 1, pErr
		}
		entries, eol, err = ParseDotEnv(raw)
		zeroByteSlice(raw)
		if err != nil {
			return 1, err
		}
	}

	vars := make(map[string]string)
	var blockedDangerous []string
	for _, e := range entries {
		if e.Kind == "var" {
			if !opts.AllowDangerous && isDangerousInjectedEnvKey(e.Key) {
				blockedDangerous = append(blockedDangerous, e.Key)
				continue
			}
			vars[e.Key] = e.Value
		}
	}
	if len(blockedDangerous) > 0 {
		sort.Strings(blockedDangerous)
		return 3, fmt.Errorf("blocked dangerous execution-hijacking env variable(s): %s (pass --allow-dangerous to override)", strings.Join(blockedDangerous, ", "))
	}

	if opts.MaterializeEphemeral {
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
		} else if strings.HasSuffix(low, ".gitm") && HasEncryptedVaultStructure(raw) {
			kind = "vault"
		} else if strings.HasSuffix(low, ".sealed") && strings.Contains(string(raw), armor.Header) {
			kind = "sealed"
		}
		gitIgnored := pkgGit.SafeReadOnly(root, "check-ignore", "-q", name).Run() == nil

		sum := EnvFileSummary{
			Name:         name,
			Kind:         kind,
			GitIgnored:   gitIgnored,
			SizeBytes:    info.Size(),
			HasVaultMate: existing[name+".gitm"],
		}
		if kind == "vault" {
			specs, _ := extractRecipientHeadersFromRaw(raw)
			if _, parsedLabels, parseErr := ParseRecipientStrings(specs); parseErr == nil {
				sum.Recipients = parsedLabels
			}
			sum.CryptoMode = classifyVaultCryptoMode(specs)
			if vMeta, vVer, mErr := inspectVaultMetadataFromRaw(raw); mErr == nil {
				sum.VaultVersion = vVer
				sum.VaultMetadata = vMeta
			} else if vVer > 0 {
				sum.VaultVersion = vVer
			}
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
				if kind == "plaintext" && sum.HasVaultMate && sum.VarCount > 0 {
					if matches, readable := PlaintextMatchesLocalVault(filepath.Join(root, name+".gitm"), raw, parsed); readable && !matches {
						sum.DriftFromPlaintext = true
					}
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

// AutoShadowOptions configures zero-command .env -> .env.gitm encryption on commit/init.
type AutoShadowOptions struct {
	StageEncrypted  bool
	Force           bool
	ExtraRecipients []string
}

// AutoShadowResult summarizes files encrypted, preserved, or staged during AutoShadow.
type AutoShadowResult struct {
	Enabled           bool     `json:"enabled"`
	Created           []string `json:"created,omitempty"`
	Updated           []string `json:"updated,omitempty"`
	Unchanged         []string `json:"unchanged,omitempty"`
	UnstagedPlain     []string `json:"unstagedPlain,omitempty"`
	StagedVaults      []string `json:"stagedVaults,omitempty"`
	GitignoreAdded    bool     `json:"gitignoreAdded"`
	EmptyAfterUnstage bool     `json:"emptyAfterUnstage,omitempty"`
}

const vaultPeerRecipientsFile = "vault_peer_recipients.json"

// CacheGitHubVaultPeerRecipients persists validated public age recipients discovered from the user's
// private GitHub vault device ring so offline commits automatically wrap .env.gitm for peer laptops.
func CacheGitHubVaultPeerRecipients(specs []string) {
	var clean []string
	seen := make(map[string]bool)
	for _, s := range specs {
		t := strings.TrimSpace(s)
		if t == "" || seen[t] {
			continue
		}
		if _, _, err := ParseRecipientStrings([]string{t}); err == nil {
			seen[t] = true
			clean = append(clean, t)
		}
	}
	path := filepath.Join(config.Dir(), vaultPeerRecipientsFile)
	if len(clean) == 0 {
		_ = os.Remove(path)
		return
	}
	b, err := json.MarshalIndent(clean, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	_ = writePrivateFileAtomic(path, b)
}

// CollectTrustedDeviceAgeRecipients returns valid public age recipients from trusted paired LAN peers
// and explicitly approved GitHub Vault peer devices (never revoked or unapproved entries).
func CollectTrustedDeviceAgeRecipients() []string {
	var out []string
	seen := make(map[string]bool)
	addValid := func(s string) {
		t := strings.TrimSpace(s)
		if t == "" || seen[t] {
			return
		}
		if _, _, err := ParseRecipientStrings([]string{t}); err == nil {
			seen[t] = true
			out = append(out, t)
		}
	}
	deviceTrustMu.Lock()
	reg := loadDeviceTrustRegistryLocked()
	deviceTrustMu.Unlock()

	if devs, err := ListPairedDevices(); err == nil {
		for _, d := range devs {
			if strings.EqualFold(d.TrustStatus, DeviceTrustStatusRevoked) {
				continue
			}
			if rec, ok := reg[d.DeviceID]; ok && rec.TrustStatus == DeviceTrustStatusRevoked {
				continue
			}
			addValid(d.AgeRecipient)
		}
	}
	peerCachePath := filepath.Join(config.Dir(), vaultPeerRecipientsFile)
	if _, err := EnsureRegularSafeFile(peerCachePath, true); err == nil {
		if raw, rErr := os.ReadFile(peerCachePath); rErr == nil {
			var cached []string
			if json.Unmarshal(raw, &cached) == nil {
				revokedKeys := make(map[string]bool)
				for _, rec := range reg {
					if rec.TrustStatus == DeviceTrustStatusRevoked {
						revokedKeys[strings.TrimSpace(rec.AgeRecipient)] = true
						revokedKeys[strings.TrimSpace(rec.EnvAgeRecipient)] = true
					}
				}
				for _, r := range cached {
					if !revokedKeys[strings.TrimSpace(r)] {
						addValid(r)
					}
				}
			}
		}
	}
	return out
}

// IsAutoShadowEnabled reports whether zero-command pre-commit .env -> .env.gitm encryption is enabled.
func IsAutoShadowEnabled(repoDir string) bool {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return false
	}
	out, err := pkgGit.SafeReadOnly(root, "config", "--bool", "--get", "gitmultiverse.autoShadowEnv").Output()
	if err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(string(out)), "true")
}

// SetAutoShadowEnabled enables or disables zero-command pre-commit .env -> .env.gitm encryption locally.
func SetAutoShadowEnabled(repoDir string, enabled bool) error {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	val := "false"
	if enabled {
		val = "true"
	}
	out, err := pkgGit.Safe(root, "config", "--local", "gitmultiverse.autoShadowEnv", val).CombinedOutput()
	if err != nil {
		return fmt.Errorf("configure autoShadowEnv failed: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func isShadowCandidateEnvFile(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low != ".env" && !strings.HasPrefix(low, ".env.") {
		return false
	}
	for _, skipSuffix := range []string{".gitm", ".sealed", ".decrypted", ".example", ".sample", ".template", ".bak", ".tmp"} {
		if strings.HasSuffix(low, skipSuffix) {
			return false
		}
	}
	return true
}

// PlaintextMatchesLocalVault decrypts a local .env*.gitm vault with this machine's keys
// and compares its secret contents against srcRaw/srcEntries without mutating disk state.
func PlaintextMatchesLocalVault(vaultPath string, srcRaw []byte, srcEntries []EnvEntry) (matches bool, readable bool) {
	if !HasEncryptedVaultStructureFile(vaultPath) {
		return false, false
	}
	decEntries, _, decDEK, fmtMeta, err := decryptVaultEntriesWithFormat(vaultPath, nil)
	if err != nil {
		return false, false
	}
	zeroByteSlice(decDEK)

	if fmtMeta != nil && fmtMeta.SnapshotSig == computeCanonicalEntriesSig(decEntries) {
		if exact, bErr := base64.StdEncoding.DecodeString(fmtMeta.ExactBytesB64); bErr == nil {
			if bytes.Equal(exact, srcRaw) {
				return true, true
			}
		}
	}
	return computeCanonicalEntriesSig(decEntries) == computeCanonicalEntriesSig(srcEntries), true
}

// CheckRepoEnvDrift quickly reports any plaintext .env* files whose contents diverge
// from their encrypted .env*.gitm shadow vault, plus whether any .env*.gitm vault exists.
func CheckRepoEnvDrift(repoDir string) (driftFiles []string, hasVault bool) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, false
	}
	dirEntries, err := os.ReadDir(root)
	if err != nil {
		return nil, false
	}
	existing := make(map[string]bool, len(dirEntries))
	for _, ent := range dirEntries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		existing[name] = true
		low := strings.ToLower(name)
		if (low == ".env.gitm" || (strings.HasPrefix(low, ".env.") && strings.HasSuffix(low, ".gitm"))) && HasEncryptedVaultStructureFile(filepath.Join(root, name)) {
			hasVault = true
		}
	}
	if !hasVault {
		return nil, false
	}
	for _, ent := range dirEntries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if !isShadowCandidateEnvFile(name) || !existing[name+".gitm"] {
			continue
		}
		fullPlain := filepath.Join(root, name)
		if _, fErr := EnsureRegularSafeFile(fullPlain, true); fErr != nil {
			continue
		}
		raw, rErr := os.ReadFile(fullPlain)
		if rErr != nil {
			continue
		}
		entries, _, pErr := ParseDotEnv(raw)
		if pErr == nil {
			varCount := 0
			for _, e := range entries {
				if e.Kind == "var" {
					varCount++
				}
			}
			if varCount > 0 {
				if matches, readable := PlaintextMatchesLocalVault(filepath.Join(root, name+".gitm"), raw, entries); readable && !matches {
					driftFiles = append(driftFiles, name)
				}
			}
		}
		zeroByteSlice(raw)
	}
	sort.Strings(driftFiles)
	return driftFiles, hasVault
}

func shadowVaultMatchesPlaintext(vaultPath string, srcRaw []byte, srcEntries []EnvEntry, requiredExtra []string) bool {
	contentMatches, readable := PlaintextMatchesLocalVault(vaultPath, srcRaw, srcEntries)
	if !readable || !contentMatches {
		return false
	}
	if len(requiredExtra) == 0 {
		return true
	}
	existingSpecs, _ := ReadVaultRecipientSpecs(vaultPath)
	have := make(map[string]bool, len(existingSpecs))
	for _, s := range existingSpecs {
		have[strings.TrimSpace(s)] = true
	}
	for _, req := range requiredExtra {
		if t := strings.TrimSpace(req); t != "" && !have[t] {
			return false
		}
	}
	return true
}

// AutoShadowRepoEnvFiles automatically encrypts plaintext .env* files in repoDir into PQ .env*.gitm
// vaults without deleting plaintext files on disk or churning unchanged vaults.
func AutoShadowRepoEnvFiles(repoDir string, opts AutoShadowOptions) (*AutoShadowResult, error) {
	root, ok := pkgGit.ResolveGitWorktreeRoot(repoDir)
	if !ok {
		return nil, fmt.Errorf("not a valid Git repository (.git required): %s", repoDir)
	}
	enabled := opts.Force || IsAutoShadowEnabled(root)
	res := &AutoShadowResult{Enabled: enabled}
	if !enabled {
		return res, nil
	}

	dirEntries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var candidateNames []string
	for _, ent := range dirEntries {
		if ent.IsDir() {
			continue
		}
		if isShadowCandidateEnvFile(ent.Name()) {
			candidateNames = append(candidateNames, ent.Name())
		}
	}
	sort.Strings(candidateNames)
	if len(candidateNames) == 0 {
		return res, nil
	}

	desiredExtra := make([]string, 0, len(opts.ExtraRecipients)+4)
	seenRecip := make(map[string]bool)
	for _, r := range append(opts.ExtraRecipients, CollectTrustedDeviceAgeRecipients()...) {
		t := strings.TrimSpace(r)
		if t != "" && !seenRecip[t] {
			seenRecip[t] = true
			desiredExtra = append(desiredExtra, t)
		}
	}

	res.GitignoreAdded = ensureGitignoreHasEnvRules(root)
	stagedPlainSet := make(map[string]bool)
	if opts.StageEncrypted {
		if out, sErr := pkgGit.SafeReadOnly(root, "diff", "--cached", "--name-only", "--diff-filter=AM").Output(); sErr == nil {
			for _, line := range strings.Split(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n") {
				if p := strings.TrimSpace(line); p != "" {
					stagedPlainSet[p] = true
				}
			}
		}
	}

	hasHEAD := pkgGit.SafeReadOnly(root, "rev-parse", "--verify", "HEAD").Run() == nil
	vaultNames := make([]string, 0, len(candidateNames))
	for _, name := range candidateNames {
		absSrc := filepath.Join(root, name)
		if _, fErr := EnsureRegularSafeFile(absSrc, true); fErr != nil {
			return nil, fmt.Errorf("unsafe env file %s: %w", name, fErr)
		}
		rawSrc, rErr := os.ReadFile(absSrc)
		if rErr != nil {
			return nil, rErr
		}
		srcEntries, _, pErr := ParseDotEnv(rawSrc)
		if pErr != nil {
			zeroByteSlice(rawSrc)
			continue
		}
		varCount := 0
		for _, e := range srcEntries {
			if e.Kind == "var" {
				varCount++
			}
		}
		if varCount == 0 {
			zeroByteSlice(rawSrc)
			continue
		}

		vaultName := name + ".gitm"
		vaultPath := filepath.Join(root, vaultName)
		vaultNames = append(vaultNames, vaultName)
		_, statErr := os.Lstat(vaultPath)
		vaultExisted := statErr == nil

		if shadowVaultMatchesPlaintext(vaultPath, rawSrc, srcEntries, desiredExtra) {
			zeroByteSlice(rawSrc)
			res.Unchanged = append(res.Unchanged, vaultName)
		} else {
			zeroByteSlice(rawSrc)
			lockRes, lErr := LockEnvFileWithOptions(root, name, vaultName, EnvLockOptions{
				IncludeLocal:    true,
				ExtraRecipients: desiredExtra,
				EnsureIgnore:    true,
			})
			if lErr != nil {
				return nil, fmt.Errorf("auto-shadow %s failed: %w", name, lErr)
			}
			res.GitignoreAdded = res.GitignoreAdded || lockRes.GitignoreAdded
			if vaultExisted {
				res.Updated = append(res.Updated, vaultName)
			} else {
				res.Created = append(res.Created, vaultName)
			}
		}

		if opts.StageEncrypted && stagedPlainSet[name] {
			trackedInHEAD := hasHEAD && pkgGit.SafeReadOnly(root, "cat-file", "-e", "HEAD:"+name).Run() == nil
			if !trackedInHEAD {
				if pkgGit.Safe(root, "rm", "--cached", "-q", "--", name).Run() == nil {
					res.UnstagedPlain = append(res.UnstagedPlain, name)
				}
			}
		}
	}

	if opts.StageEncrypted {
		candidates := append([]string{".gitignore"}, vaultNames...)
		statusArgs := append([]string{"status", "--porcelain", "--"}, candidates...)
		if stOut, stErr := pkgGit.SafeReadOnly(root, statusArgs...).Output(); stErr == nil {
			var toStage []string
			seenStage := make(map[string]bool)
			for _, line := range strings.Split(strings.ReplaceAll(string(stOut), "\r\n", "\n"), "\n") {
				if len(line) < 4 {
					continue
				}
				rel := strings.TrimSpace(line[3:])
				rel = strings.Trim(rel, `"`)
				if idx := strings.Index(rel, " -> "); idx >= 0 {
					rel = rel[idx+4:]
				}
				if rel != "" && !seenStage[rel] {
					seenStage[rel] = true
					toStage = append(toStage, rel)
				}
			}
			if len(toStage) > 0 {
				addArgs := append([]string{"add", "--"}, toStage...)
				if addOut, addErr := pkgGit.Safe(root, addArgs...).CombinedOutput(); addErr != nil {
					return nil, fmt.Errorf("stage auto-shadowed files failed: %s (%w)", strings.TrimSpace(string(addOut)), addErr)
				}
				for _, p := range toStage {
					if strings.HasSuffix(p, ".gitm") {
						res.StagedVaults = append(res.StagedVaults, p)
					}
				}
			}
		}
		if len(res.UnstagedPlain) > 0 && len(res.StagedVaults) == 0 {
			if hasHEAD {
				if pkgGit.SafeReadOnly(root, "diff", "--cached", "--quiet", "HEAD").Run() == nil {
					res.EmptyAfterUnstage = true
				}
			} else if out, dErr := pkgGit.SafeReadOnly(root, "diff", "--cached", "--name-only").Output(); dErr == nil && strings.TrimSpace(string(out)) == "" {
				res.EmptyAfterUnstage = true
			}
		}
	}

	return res, nil
}
