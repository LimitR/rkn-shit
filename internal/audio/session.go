package audio

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"rknshit-phone/internal/keys"
)

// ── SharedSession (X25519 ECDH path) ─────────────────────────────────────────

// SharedSession encrypts/decrypts audio frames with a pre-derived AES-256-GCM
// key (from X25519 ECDH). No per-call handshake needed.
//
// Packet wire format: [12-byte random nonce][ciphertext + 16-byte GCM tag]
type SharedSession struct {
	gcm cipher.AEAD
}

// NewSharedSession creates a SharedSession from a 32-byte AES-256-GCM key.
func NewSharedSession(key []byte) (*SharedSession, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("shared session: key must be 32 bytes, got %d", len(key))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("shared session: aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("shared session: gcm: %w", err)
	}
	return &SharedSession{gcm: gcm}, nil
}

// Seal encrypts plaintext with a fresh random nonce.
// Returns [nonce(12) | ciphertext | GCM-tag(16)].
func (s *SharedSession) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("shared session: nonce: %w", err)
	}
	ct := s.gcm.Seal(nil, nonce, plaintext, nil)
	return append(nonce, ct...), nil
}

// Open decrypts a packet produced by Seal.
// Returns an error if the packet is too short or authentication fails —
// callers should silently skip such packets (they're from other participants).
func (s *SharedSession) Open(packet []byte) ([]byte, error) {
	const overhead = 12 + 16 // nonce + GCM tag
	if len(packet) < overhead {
		return nil, fmt.Errorf("shared session: packet too short (%d bytes)", len(packet))
	}
	return s.gcm.Open(nil, packet[:12], packet[12:], nil)
}

// Session holds the AES-256-GCM context for one call.
type Session struct {
	key       []byte
	nonceBase []byte
	gcm       cipher.AEAD
}

// NewSession generates a random AES-256-GCM session key, wraps it using the
// receiver's RSA public key, and returns the Session and the opaque token.
func NewSession(receiverPubPEM string) (*Session, string, error) {
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, "", fmt.Errorf("audio: session: generate key: %w", err)
	}
	nonceBase := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, nonceBase); err != nil {
		return nil, "", fmt.Errorf("audio: session: generate nonce: %w", err)
	}

	plain := hex.EncodeToString(key) + ":" + hex.EncodeToString(nonceBase)
	token, err := keys.Encrypt(plain, receiverPubPEM)
	if err != nil {
		return nil, "", fmt.Errorf("audio: session: encrypt key material: %w", err)
	}

	s, err := newSession(key, nonceBase)
	if err != nil {
		return nil, "", err
	}
	return s, token, nil
}

// SessionFromToken decrypts an token and reconstructs the Session.
func SessionFromToken(token, privPEM string) (*Session, error) {
	plain, err := keys.Decrypt(token, privPEM)
	if err != nil {
		return nil, fmt.Errorf("audio: session: decrypt: %w", err)
	}
	parts := strings.SplitN(strings.TrimSpace(plain), ":", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("audio: session: malformed key material")
	}
	key, err := hex.DecodeString(parts[0])
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("audio: session: invalid key")
	}
	nonceBase, err := hex.DecodeString(parts[1])
	if err != nil || len(nonceBase) != 12 {
		return nil, fmt.Errorf("audio: session: invalid nonce")
	}
	return newSession(key, nonceBase)
}

func newSession(key, nonceBase []byte) (*Session, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("audio: session: aes: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("audio: session: gcm: %w", err)
	}
	return &Session{key: key, nonceBase: nonceBase, gcm: gcm}, nil
}

func (s *Session) nonceForSeq(seq uint16) []byte {
	nonce := make([]byte, 12)
	copy(nonce, s.nonceBase)
	nonce[10] ^= byte(seq >> 8)
	nonce[11] ^= byte(seq)
	return nonce
}

// Encrypt seals plaintext for frame seq.
func (s *Session) Encrypt(seq uint16, plaintext []byte) ([]byte, error) {
	return s.gcm.Seal(nil, s.nonceForSeq(seq), plaintext, nil), nil
}

// Decrypt opens ciphertext for frame seq.
func (s *Session) Decrypt(seq uint16, ciphertext []byte) ([]byte, error) {
	plain, err := s.gcm.Open(nil, s.nonceForSeq(seq), ciphertext, nil)
	if err != nil {
		return nil, fmt.Errorf("audio: session: seq %d: integrity check failed", seq)
	}
	return plain, nil
}
