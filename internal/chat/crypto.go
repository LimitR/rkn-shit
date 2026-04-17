package chat

import (
	"encoding/base64"
	"fmt"

	"rknshit-phone/internal/audio"
	"rknshit-phone/internal/keys"
)

// EncryptForContact encrypts plaintext for the named contact.
//
// If the contact has an X25519 key, uses AES-256-GCM with the ECDH-derived
// shared key (symmetric — both parties can encrypt and decrypt).
//
// If the contact has an RSA key, uses RSA-OAEP + AES-256-GCM (asymmetric —
// only the recipient's private key can decrypt).
//
// Returns an opaque base64 token prefixed with "x25519:" or "rsa:" so
// DecryptFromContact can choose the right path.
func EncryptForContact(plaintext, contact string) (string, error) {
	// Try X25519 first.
	if key, err := sharedKeyForContact(contact); err == nil {
		sess, err := audio.NewSharedSession(key)
		if err != nil {
			return "", fmt.Errorf("chat: encrypt x25519: %w", err)
		}
		ct, err := sess.Seal([]byte(plaintext))
		if err != nil {
			return "", fmt.Errorf("chat: seal: %w", err)
		}
		return "x25519:" + base64.StdEncoding.EncodeToString(ct), nil
	}

	// Fall back to RSA.
	contacts, err := keys.LoadContacts()
	if err != nil {
		return "", fmt.Errorf("chat: load rsa contacts: %w", err)
	}
	theirPub, ok := contacts[contact]
	if !ok {
		return "", fmt.Errorf("chat: no key found for contact %q — add them in Keys tab", contact)
	}
	token, err := keys.Encrypt(plaintext, theirPub)
	if err != nil {
		return "", fmt.Errorf("chat: rsa encrypt: %w", err)
	}
	return "rsa:" + token, nil
}

// DecryptFromContact decrypts a token received from the named contact.
// The token must have been produced by EncryptForContact (prefixed "x25519:" or "rsa:").
func DecryptFromContact(token, contact string) (string, error) {
	if len(token) > 7 && token[:7] == "x25519:" {
		raw, err := base64.StdEncoding.DecodeString(token[7:])
		if err != nil {
			return "", fmt.Errorf("chat: invalid x25519 token (base64): %w", err)
		}
		key, err := sharedKeyForContact(contact)
		if err != nil {
			return "", fmt.Errorf("chat: no X25519 key for contact %q: %w", contact, err)
		}
		sess, err := audio.NewSharedSession(key)
		if err != nil {
			return "", fmt.Errorf("chat: x25519 session: %w", err)
		}
		plain, err := sess.Open(raw)
		if err != nil {
			return "", fmt.Errorf("chat: authentication failed — wrong key or corrupted token")
		}
		return string(plain), nil
	}

	if len(token) > 4 && token[:4] == "rsa:" {
		priv, err := keys.LoadPrivateKey()
		if err != nil {
			return "", fmt.Errorf("chat: load private key: %w", err)
		}
		return keys.Decrypt(token[4:], priv)
	}

	return "", fmt.Errorf("chat: unrecognised token format (expected 'x25519:...' or 'rsa:...')")
}

// SharedKeyForContact derives an X25519 shared key with the named contact.
// Returns an error if the contact doesn't have an X25519 key or we don't have
// our own X25519 private key.
func sharedKeyForContact(contact string) ([]byte, error) {
	contacts, err := keys.LoadX25519Contacts()
	if err != nil {
		return nil, err
	}
	theirPub, ok := contacts[contact]
	if !ok {
		return nil, fmt.Errorf("no X25519 key for %q", contact)
	}
	myPriv, err := keys.LoadX25519PrivateKey()
	if err != nil {
		return nil, err
	}
	return keys.DeriveSharedKey(myPriv, theirPub)
}

// SharedKeyForContactExported is the exported version for use in the stego screen.
func SharedKeyForContactExported(contact string) ([]byte, error) {
	return sharedKeyForContact(contact)
}
