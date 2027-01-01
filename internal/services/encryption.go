package services

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/ssh"
)

const (
	pbkdf2Iterations          = 100000
	passphraseArgon2Prefix    = "GMA2:"
	passphraseArgon2SaltBytes = 16
	passphraseArgon2Time      = 3
	passphraseArgon2MemKiB    = 64 * 1024
	passphraseArgon2Threads   = 4
	passphraseArgon2KeyLen    = 32
)

// EncryptionService handles encryption/decryption of sensitive data
type EncryptionService struct {
	masterKey []byte
}

// NewEncryptionService creates a new encryption service
func NewEncryptionService(masterKey string) (*EncryptionService, error) {
	if masterKey == "" {
		return nil, errors.New("master key cannot be empty")
	}

	// Derive a 32-byte key from the master key using SHA-256
	hash := sha256.Sum256([]byte(masterKey))

	return &EncryptionService{
		masterKey: hash[:],
	}, nil
}

// NewSaltedEncryptionService derives a 32-byte AES-256 key using PBKDF2-HMAC-SHA256.
func NewSaltedEncryptionService(masterKey string, salt []byte) (*EncryptionService, error) {
	if masterKey == "" {
		return nil, errors.New("master key cannot be empty")
	}
	if len(salt) < 8 {
		return nil, errors.New("salt must be at least 8 bytes")
	}
	derived := pbkdf2.Key([]byte(masterKey), salt, pbkdf2Iterations, 32, sha256.New)
	return &EncryptionService{
		masterKey: derived,
	}, nil
}

// GenerateRandomSalt generates a cryptographically random 16-byte salt.
func GenerateRandomSalt() ([]byte, error) {
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}
	return salt, nil
}

// SealWithPassphraseArgon2id encrypts arbitrary plaintext under a human passphrase using
// Argon2id (t=3, m=64 MiB, p=4), a fresh 16-byte CSPRNG salt, and AES-256-GCM bound to AAD.
func SealWithPassphraseArgon2id(passphrase string, plaintext []byte) (string, error) {
	if strings.TrimSpace(passphrase) == "" {
		return "", errors.New("passphrase is required")
	}
	salt := make([]byte, passphraseArgon2SaltBytes)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", fmt.Errorf("generate Argon2id salt: %w", err)
	}
	key := argon2.IDKey([]byte(passphrase), salt, passphraseArgon2Time, passphraseArgon2MemKiB, passphraseArgon2Threads, passphraseArgon2KeyLen)
	defer zeroByteSlice(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("create GCM: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	aad := make([]byte, 0, len(passphraseArgon2Prefix)+len(salt))
	aad = append(aad, passphraseArgon2Prefix...)
	aad = append(aad, salt...)
	sealed := gcm.Seal(nonce, nonce, plaintext, aad)
	return passphraseArgon2Prefix + base64.StdEncoding.EncodeToString(salt) + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

// OpenWithPassphraseArgon2id decrypts a GMA2-encoded Argon2id+AES-256-GCM envelope.
func OpenWithPassphraseArgon2id(passphrase, sealed string) ([]byte, error) {
	if strings.TrimSpace(passphrase) == "" {
		return nil, errors.New("passphrase is required")
	}
	if !strings.HasPrefix(sealed, passphraseArgon2Prefix) {
		return nil, errors.New("unsupported sealed envelope format (expected Argon2id GMA2 prefix)")
	}
	parts := strings.SplitN(strings.TrimPrefix(sealed, passphraseArgon2Prefix), ":", 2)
	if len(parts) != 2 {
		return nil, errors.New("malformed GMA2 sealed envelope")
	}
	salt, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil || len(salt) != passphraseArgon2SaltBytes {
		return nil, errors.New("invalid GMA2 salt")
	}
	payload, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("decode GMA2 ciphertext: %w", err)
	}
	key := argon2.IDKey([]byte(passphrase), salt, passphraseArgon2Time, passphraseArgon2MemKiB, passphraseArgon2Threads, passphraseArgon2KeyLen)
	defer zeroByteSlice(key)

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create GCM: %w", err)
	}
	nonceSize := gcm.NonceSize()
	if len(payload) < nonceSize+gcm.Overhead() {
		return nil, errors.New("GMA2 ciphertext too short")
	}
	aad := make([]byte, 0, len(passphraseArgon2Prefix)+len(salt))
	aad = append(aad, passphraseArgon2Prefix...)
	aad = append(aad, salt...)
	return gcm.Open(nil, payload[:nonceSize], payload[nonceSize:], aad)
}

var validSSHKeyNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

var reservedOpenSSHFilenames = map[string]bool{
	"config":          true,
	"authorized_keys": true,
	"authorized_keys2": true,
	"known_hosts":     true,
	"known_hosts2":    true,
	"rc":              true,
	"environment":     true,
	"allowed_signers": true,
}

// ValidateSSHKeyName enforces a strict safe SSH filename allowlist and blocks traversal/OpenSSH control files.
func ValidateSSHKeyName(keyName string) error {
	trimmed := strings.TrimSpace(keyName)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return errors.New("SSH key name cannot be empty")
	}
	if strings.HasPrefix(trimmed, ".") || strings.HasPrefix(trimmed, "-") || strings.Contains(trimmed, "..") {
		return fmt.Errorf("invalid SSH key name %q: must not start with '.'/'-' or contain '..'", keyName)
	}
	if !validSSHKeyNameRe.MatchString(trimmed) {
		return fmt.Errorf("invalid SSH key name %q: only letters, digits, '.', '_', and '-' are allowed", keyName)
	}
	low := strings.ToLower(trimmed)
	if reservedOpenSSHFilenames[low] || strings.HasSuffix(low, ".pub") {
		return fmt.Errorf("invalid SSH key name %q: reserved OpenSSH filename", keyName)
	}
	return nil
}

// WriteSSHKeyToDisk writes the private and public SSH key pair into ~/.ssh/ safely without overwriting existing keys or symlinks.
func WriteSSHKeyToDisk(keyName, privateKeyPEM, publicKey string) (string, error) {
	if err := ValidateSSHKeyName(keyName); err != nil {
		return "", err
	}
	trimmedName := strings.TrimSpace(keyName)
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(sshDir, 0700); err != nil {
		return "", fmt.Errorf("create ~/.ssh dir: %w", err)
	}
	if info, lErr := os.Lstat(sshDir); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("refusing symlink ~/.ssh directory")
	}
	realSSHDir, rErr := filepath.EvalSymlinks(sshDir)
	if rErr != nil {
		realSSHDir = sshDir
	}
	privPath := filepath.Join(realSSHDir, trimmedName)
	if filepath.Dir(filepath.Clean(privPath)) != filepath.Clean(realSSHDir) {
		return "", errors.New("invalid SSH key destination outside ~/.ssh")
	}
	if info, lErr := os.Lstat(privPath); lErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("refusing to overwrite symlink at %s", privPath)
		}
		return "", fmt.Errorf("SSH private key %q already exists on disk", trimmedName)
	} else if !os.IsNotExist(lErr) {
		return "", fmt.Errorf("check private key path: %w", lErr)
	}
	pubPath := privPath + ".pub"
	if info, lErr := os.Lstat(pubPath); lErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing to overwrite symlink at %s", pubPath)
	}
	privFile, err := os.OpenFile(privPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", fmt.Errorf("write private key: %w", err)
	}
	if _, wErr := privFile.WriteString(privateKeyPEM); wErr != nil {
		_ = privFile.Close()
		return "", fmt.Errorf("write private key: %w", wErr)
	}
	if cErr := privFile.Close(); cErr != nil {
		return "", fmt.Errorf("close private key: %w", cErr)
	}
	pubFile, err := os.OpenFile(pubPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		if os.IsExist(err) {
			if wfErr := os.WriteFile(pubPath, []byte(publicKey), 0644); wfErr != nil {
				return "", fmt.Errorf("write public key: %w", wfErr)
			}
			return privPath, nil
		}
		return "", fmt.Errorf("write public key: %w", err)
	}
	if _, wErr := pubFile.WriteString(publicKey); wErr != nil {
		_ = pubFile.Close()
		return "", fmt.Errorf("write public key: %w", wErr)
	}
	_ = pubFile.Close()
	return privPath, nil
}

// Encrypt encrypts plaintext using AES-256-GCM
func (es *EncryptionService) Encrypt(plaintext string) (string, error) {
	return es.EncryptBytes([]byte(plaintext))
}

// EncryptBytes encrypts byte slice using AES-256-GCM
func (es *EncryptionService) EncryptBytes(plaintext []byte) (string, error) {
	block, err := aes.NewCipher(es.masterKey)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(ciphertext), nil
}

// Decrypt decrypts ciphertext using AES-256-GCM
func (es *EncryptionService) Decrypt(ciphertext string) (string, error) {
	bytes, err := es.DecryptBytes(ciphertext)
	return string(bytes), err
}

// DecryptBytes decrypts base64-encoded ciphertext
func (es *EncryptionService) DecryptBytes(ciphertext string) ([]byte, error) {
	data, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("failed to decode base64: %w", err)
	}

	block, err := aes.NewCipher(es.masterKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("failed to create GCM: %w", err)
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return nil, errors.New("ciphertext too short")
	}

	nonce, ciphertextBytes := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, ciphertextBytes, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to decrypt: %w", err)
	}

	return plaintext, nil
}

// GenerateSSHKeyPair generates a new SSH key pair (ED25519 or RSA)
func (es *EncryptionService) GenerateSSHKeyPair(keyType string, bits int) (privateKey, publicKey, fingerprint string, err error) {
	var pubKey ssh.PublicKey
	var privKey interface{}

	switch keyType {
	case "ed25519":
		edPub, edPriv, genErr := ed25519.GenerateKey(rand.Reader)
		if genErr != nil {
			return "", "", "", fmt.Errorf("failed to generate ed25519 key: %w", genErr)
		}
		privKey = edPriv
		pubKey, err = ssh.NewPublicKey(edPub)
		if err != nil {
			return "", "", "", fmt.Errorf("failed to create ed25519 public key: %w", err)
		}
	case "rsa":
		if bits == 0 {
			bits = 4096
		}
		if bits < 2048 {
			return "", "", "", fmt.Errorf("RSA key size %d is below minimum 2048 bits", bits)
		}
		rsaPriv, genErr := rsa.GenerateKey(rand.Reader, bits)
		if genErr != nil {
			return "", "", "", fmt.Errorf("failed to generate rsa key: %w", genErr)
		}
		privKey = rsaPriv
		pubKey, err = ssh.NewPublicKey(&rsaPriv.PublicKey)
		if err != nil {
			return "", "", "", fmt.Errorf("failed to create rsa public key: %w", err)
		}
	default:
		return "", "", "", fmt.Errorf("unsupported key type: %s", keyType)
	}

	// Serialize private key to PEM
	privateKeyPEM, err := serializePrivateKeyToPEM(privKey)
	if err != nil {
		return "", "", "", fmt.Errorf("failed to serialize private key: %w", err)
	}

	// Generate fingerprint
	fingerprint = ssh.FingerprintSHA256(pubKey)

	return privateKeyPEM, string(ssh.MarshalAuthorizedKey(pubKey)), fingerprint, nil
}

// serializePrivateKeyToPEM serializes a private key to PEM format
func serializePrivateKeyToPEM(key interface{}) (string, error) {
	var pemBlock *pem.Block

	switch k := key.(type) {
	case ed25519.PrivateKey:
		pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			return "", err
		}
		pemBlock = &pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: pkcs8Bytes,
		}
	case *ed25519.PrivateKey:
		pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(*k)
		if err != nil {
			return "", err
		}
		pemBlock = &pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: pkcs8Bytes,
		}
	case *rsa.PrivateKey:
		pkcs8Bytes, err := x509.MarshalPKCS8PrivateKey(k)
		if err != nil {
			return "", err
		}
		pemBlock = &pem.Block{
			Type:  "PRIVATE KEY",
			Bytes: pkcs8Bytes,
		}
	default:
		return "", fmt.Errorf("unsupported key type: %T", key)
	}

	return string(pem.EncodeToMemory(pemBlock)), nil
}
