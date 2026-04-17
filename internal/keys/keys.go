// Package keys manages RSA-4096 key pairs, X25519 ECDH key pairs, and contacts.
// Keys are stored in ~/.rknshit (or the app-private dir on mobile).
package keys

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/hkdf"
)

// DataDir is where keys and contacts are stored.
// On desktop: ~/.rknshit
// On Android/iOS: set via InitDataDir() from the Fyne app storage root.
var DataDir = func() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return ".rknshit"
	}
	return filepath.Join(h, ".rknshit")
}()

// InitDataDir sets DataDir to the given root (e.g. Fyne app storage path).
// Call this once at startup before any key operations.
func InitDataDir(root string) {
	DataDir = root
}

// GenerateKeyPair creates a new RSA-4096 key pair and returns both as PEM strings.
func GenerateKeyPair() (privatePEM, publicPEM string, err error) {
	key, err := rsa.GenerateKey(rand.Reader, 4096)
	if err != nil {
		return "", "", fmt.Errorf("generate key: %w", err)
	}
	privPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(key),
	})
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", fmt.Errorf("marshal public key: %w", err)
	}
	pubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	return string(privPEM), string(pubPEM), nil
}

// Encrypt encrypts message for the owner of recipientPublicPEM using
// hybrid encryption (RSA-OAEP wraps an AES-256-GCM key).
func Encrypt(message, recipientPublicPEM string) (string, error) {
	pub, err := ParsePublicPEM(recipientPublicPEM)
	if err != nil {
		return "", err
	}

	aesKey := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, aesKey); err != nil {
		return "", err
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}

	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCM(block)
	ct := gcm.Seal(nil, nonce, []byte(message), nil)

	encKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, aesKey, nil)
	if err != nil {
		return "", fmt.Errorf("RSA encrypt: %w", err)
	}

	bundle := tokenBundle{
		V:     1,
		Key:   base64.StdEncoding.EncodeToString(encKey),
		Nonce: base64.StdEncoding.EncodeToString(nonce),
		CT:    base64.StdEncoding.EncodeToString(ct),
	}
	raw, _ := json.Marshal(bundle)
	return base64.StdEncoding.EncodeToString(raw), nil
}

// Decrypt decrypts a token produced by Encrypt using the given private key PEM.
func Decrypt(token, privateKeyPEM string) (string, error) {
	priv, err := ParsePrivatePEM(privateKeyPEM)
	if err != nil {
		return "", err
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(token))
	if err != nil {
		return "", fmt.Errorf("invalid token (base64): %w", err)
	}
	var b tokenBundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return "", fmt.Errorf("invalid token (json): %w", err)
	}

	encKey, _ := base64.StdEncoding.DecodeString(b.Key)
	nonce, _ := base64.StdEncoding.DecodeString(b.Nonce)
	ct, _ := base64.StdEncoding.DecodeString(b.CT)

	aesKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, encKey, nil)
	if err != nil {
		return "", fmt.Errorf("decryption failed — wrong private key or corrupt token")
	}

	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", fmt.Errorf("integrity check failed — message was tampered with")
	}
	return string(plain), nil
}

// Fingerprint returns a short hex fingerprint of a public key PEM.
func Fingerprint(publicPEM string) (string, error) {
	key, err := ParsePublicPEM(publicPEM)
	if err != nil {
		return "", err
	}
	der, _ := x509.MarshalPKIXPublicKey(key)
	h := sha256.Sum256(der)
	var parts []string
	for i := 0; i < 8; i++ {
		parts = append(parts, fmt.Sprintf("%02x%02x", h[i*2], h[i*2+1]))
	}
	return strings.Join(parts, ":"), nil
}

// SaveKeyPair writes the key pair to DataDir.
func SaveKeyPair(privatePEM, publicPEM string) error {
	if err := os.MkdirAll(DataDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(DataDir, "private.pem"), []byte(privatePEM), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(DataDir, "public.pem"), []byte(publicPEM), 0644)
}

// LoadPrivateKey reads the private key PEM from DataDir.
func LoadPrivateKey() (string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "private.pem"))
	if err != nil {
		return "", fmt.Errorf("no private key found — generate one in Keys screen")
	}
	return string(raw), nil
}

// LoadPublicKey reads the public key PEM from DataDir.
func LoadPublicKey() (string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "public.pem"))
	if err != nil {
		return "", fmt.Errorf("no public key found — generate one in Keys screen")
	}
	return string(raw), nil
}

// HasKeyPair returns true if a key pair exists.
func HasKeyPair() bool {
	_, err := os.Stat(filepath.Join(DataDir, "private.pem"))
	return err == nil
}

// LoadContacts returns the saved contacts map (name → public key PEM).
func LoadContacts() (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "contacts.json"))
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c map[string]string
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("contacts file corrupt: %w", err)
	}
	return c, nil
}

// SaveContact adds or updates a contact's public key PEM.
func SaveContact(name, publicPEM string) error {
	if _, err := ParsePublicPEM(publicPEM); err != nil {
		return fmt.Errorf("invalid public key: %w", err)
	}
	contacts, err := LoadContacts()
	if err != nil {
		return err
	}
	contacts[name] = strings.TrimSpace(publicPEM)
	return writeContacts(contacts)
}

// RemoveContact deletes a contact by name.
func RemoveContact(name string) error {
	contacts, err := LoadContacts()
	if err != nil {
		return err
	}
	if _, ok := contacts[name]; !ok {
		return fmt.Errorf("contact %q not found", name)
	}
	delete(contacts, name)
	return writeContacts(contacts)
}

// ParsePublicPEM parses a PEM-encoded RSA public key.
func ParsePublicPEM(s string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(s)))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse public key: %w", err)
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA public key")
	}
	return rsaPub, nil
}

// ParsePrivatePEM parses a PEM-encoded RSA private key.
func ParsePrivatePEM(s string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(strings.TrimSpace(s)))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM block")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse private key: %w", err)
	}
	return key, nil
}

// ── X25519 ECDH key pair ──────────────────────────────────────────────────────

// GenerateX25519Pair creates a new X25519 key pair and returns both as
// raw-bytes encoded in standard base64.
func GenerateX25519Pair() (privB64, pubB64 string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate X25519 key: %w", err)
	}
	return base64.StdEncoding.EncodeToString(key.Bytes()),
		base64.StdEncoding.EncodeToString(key.PublicKey().Bytes()),
		nil
}

// SaveX25519Pair writes the X25519 key pair to DataDir.
func SaveX25519Pair(privB64, pubB64 string) error {
	if err := os.MkdirAll(DataDir, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(DataDir, "x25519_private.key"), []byte(privB64), 0600); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(DataDir, "x25519_public.key"), []byte(pubB64), 0644)
}

// LoadX25519PrivateKey reads the X25519 private key (base64) from DataDir.
func LoadX25519PrivateKey() (string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "x25519_private.key"))
	if err != nil {
		return "", fmt.Errorf("no X25519 private key — generate one in Keys screen")
	}
	return strings.TrimSpace(string(raw)), nil
}

// LoadX25519PublicKey reads the X25519 public key (base64) from DataDir.
func LoadX25519PublicKey() (string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "x25519_public.key"))
	if err != nil {
		return "", fmt.Errorf("no X25519 public key — generate one in Keys screen")
	}
	return strings.TrimSpace(string(raw)), nil
}

// HasX25519Pair returns true if an X25519 key pair exists.
func HasX25519Pair() bool {
	_, err := os.Stat(filepath.Join(DataDir, "x25519_private.key"))
	return err == nil
}

// DeriveSharedKey performs X25519 ECDH and derives a 32-byte AES-256-GCM key
// via HKDF-SHA256. Both keys are raw bytes encoded as standard base64.
func DeriveSharedKey(myPrivB64, theirPubB64 string) ([]byte, error) {
	privBytes, err := base64.StdEncoding.DecodeString(myPrivB64)
	if err != nil {
		return nil, fmt.Errorf("decode private key: %w", err)
	}
	pubBytes, err := base64.StdEncoding.DecodeString(theirPubB64)
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	curve := ecdh.X25519()
	priv, err := curve.NewPrivateKey(privBytes)
	if err != nil {
		return nil, fmt.Errorf("parse X25519 private key: %w", err)
	}
	pub, err := curve.NewPublicKey(pubBytes)
	if err != nil {
		return nil, fmt.Errorf("parse X25519 public key: %w", err)
	}
	shared, err := priv.ECDH(pub)
	if err != nil {
		return nil, fmt.Errorf("ECDH: %w", err)
	}
	// HKDF-SHA256 → 32-byte AES-256-GCM key
	r := hkdf.New(sha256.New, shared, nil, []byte("rknshit-phone-audio-v1"))
	key := make([]byte, 32)
	if _, err := io.ReadFull(r, key); err != nil {
		return nil, fmt.Errorf("HKDF: %w", err)
	}
	return key, nil
}

// ── X25519 contacts ───────────────────────────────────────────────────────────

// LoadX25519Contacts returns the saved X25519 contacts (name → public key base64).
func LoadX25519Contacts() (map[string]string, error) {
	raw, err := os.ReadFile(filepath.Join(DataDir, "x25519_contacts.json"))
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c map[string]string
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("x25519 contacts file corrupt: %w", err)
	}
	return c, nil
}

// SaveX25519Contact adds or updates a contact's X25519 public key (base64).
func SaveX25519Contact(name, pubB64 string) error {
	pubB64 = strings.TrimSpace(pubB64)
	pubBytes, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil {
		return fmt.Errorf("invalid X25519 public key (not valid base64)")
	}
	if _, err := ecdh.X25519().NewPublicKey(pubBytes); err != nil {
		return fmt.Errorf("invalid X25519 public key: %w", err)
	}
	contacts, err := LoadX25519Contacts()
	if err != nil {
		return err
	}
	contacts[name] = pubB64
	return writeX25519Contacts(contacts)
}

// RemoveX25519Contact deletes an X25519 contact by name.
func RemoveX25519Contact(name string) error {
	contacts, err := LoadX25519Contacts()
	if err != nil {
		return err
	}
	if _, ok := contacts[name]; !ok {
		return fmt.Errorf("X25519 contact %q not found", name)
	}
	delete(contacts, name)
	return writeX25519Contacts(contacts)
}

func writeX25519Contacts(contacts map[string]string) error {
	if err := os.MkdirAll(DataDir, 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(contacts, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(DataDir, "x25519_contacts.json"), raw, 0600)
}

// ── Binary RSA hybrid encryption ─────────────────────────────────────────────

// EncryptBytes encrypts arbitrary binary data for recipientPublicPEM using
// hybrid RSA-OAEP-SHA256 + AES-256-GCM. Suitable for large payloads (images).
//
// Wire format:
//
//	[4 bytes big-endian: len(encAESKey)] [encAESKey] [12 bytes: nonce] [ciphertext+GCM-tag]
func EncryptBytes(data []byte, recipientPublicPEM string) ([]byte, error) {
	pub, err := ParsePublicPEM(recipientPublicPEM)
	if err != nil {
		return nil, err
	}
	aesKey := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, aesKey); err != nil {
		return nil, fmt.Errorf("EncryptBytes: aes key: %w", err)
	}
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("EncryptBytes: nonce: %w", err)
	}
	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCM(block)
	ct := gcm.Seal(nil, nonce, data, nil)

	encKey, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, pub, aesKey, nil)
	if err != nil {
		return nil, fmt.Errorf("EncryptBytes: RSA wrap: %w", err)
	}

	out := make([]byte, 4+len(encKey)+12+len(ct))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(encKey)))
	copy(out[4:], encKey)
	copy(out[4+len(encKey):], nonce)
	copy(out[4+len(encKey)+12:], ct)
	return out, nil
}

// DecryptBytes decrypts data produced by EncryptBytes.
func DecryptBytes(data []byte, privateKeyPEM string) ([]byte, error) {
	priv, err := ParsePrivatePEM(privateKeyPEM)
	if err != nil {
		return nil, err
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("DecryptBytes: data too short")
	}
	keyLen := int(binary.BigEndian.Uint32(data[0:4]))
	if len(data) < 4+keyLen+12+16 {
		return nil, fmt.Errorf("DecryptBytes: data truncated")
	}
	encKey := data[4 : 4+keyLen]
	nonce := data[4+keyLen : 4+keyLen+12]
	ct := data[4+keyLen+12:]

	aesKey, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, priv, encKey, nil)
	if err != nil {
		return nil, fmt.Errorf("decryption failed — wrong key or corrupt data")
	}
	block, _ := aes.NewCipher(aesKey)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, fmt.Errorf("integrity check failed — data was tampered with")
	}
	return plain, nil
}

// ── RSA internals ─────────────────────────────────────────────────────────────

type tokenBundle struct {
	V     int    `json:"v"`
	Key   string `json:"key"`
	Nonce string `json:"nonce"`
	CT    string `json:"ct"`
}

func writeContacts(contacts map[string]string) error {
	if err := os.MkdirAll(DataDir, 0700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(contacts, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(DataDir, "contacts.json"), raw, 0600)
}
