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
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/crypto/pbkdf2"
	"golang.org/x/crypto/ssh"
)

const pbkdf2Iterations = 100000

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

// HashPassword creates a SHA-256 hash of a password for local encryption
func (es *EncryptionService) HashPassword(password string) string {
	hash := sha256.Sum256([]byte(password))
	return hex.EncodeToString(hash[:])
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
