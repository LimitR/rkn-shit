package chat

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/draw"
	"image/png"

	"rknshit-phone/internal/audio"
	"rknshit-phone/internal/keys"
)

// Encrypted image wire format (first byte = scheme):
//
//	0x01  X25519 — [nonce(12) | AES-256-GCM ciphertext+tag]
//	0x02  RSA    — [4-byte big-endian key len | encAESKey | nonce(12) | ciphertext+tag]
//
// The schemed ciphertext is then packed into an NRGBA PNG image so the result
// is a valid .png file that can be shared as a photo in any messenger.
const (
	imgSchemeX25519 = byte(0x01)
	imgSchemeRSA    = byte(0x02)
)

// EncryptImageForContact encrypts imgData (any format, original bytes) for
// contact, then wraps the ciphertext inside a valid PNG container.
// The returned bytes are a valid .png file that looks like noise.
func EncryptImageForContact(imgData []byte, contact string) ([]byte, error) {
	encData, err := encryptRaw(imgData, contact)
	if err != nil {
		return nil, err
	}
	return packIntoPNG(encData)
}

// DecryptImageFromContact unwraps the PNG container, then decrypts the payload.
// Returns the original image bytes (original format — JPEG, PNG, etc.).
func DecryptImageFromContact(pngData []byte, contact string) ([]byte, error) {
	encData, err := unpackFromPNG(pngData)
	if err != nil {
		return nil, err
	}
	return decryptRaw(encData, contact)
}

// ── Crypto helpers ────────────────────────────────────────────────────────────

func encryptRaw(data []byte, contact string) ([]byte, error) {
	// X25519 path — symmetric, both sides can decrypt.
	if key, err := sharedKeyForContact(contact); err == nil {
		sess, err := audio.NewSharedSession(key)
		if err != nil {
			return nil, fmt.Errorf("chat: image x25519 session: %w", err)
		}
		ct, err := sess.Seal(data)
		if err != nil {
			return nil, fmt.Errorf("chat: image seal: %w", err)
		}
		return append([]byte{imgSchemeX25519}, ct...), nil
	}

	// RSA path — asymmetric, only recipient's private key can decrypt.
	contacts, err := keys.LoadContacts()
	if err != nil {
		return nil, fmt.Errorf("chat: load rsa contacts: %w", err)
	}
	theirPub, ok := contacts[contact]
	if !ok {
		return nil, fmt.Errorf("chat: no key for contact %q — add them in Keys tab", contact)
	}
	ct, err := keys.EncryptBytes(data, theirPub)
	if err != nil {
		return nil, fmt.Errorf("chat: image rsa encrypt: %w", err)
	}
	return append([]byte{imgSchemeRSA}, ct...), nil
}

func decryptRaw(data []byte, contact string) ([]byte, error) {
	if len(data) < 2 {
		return nil, fmt.Errorf("chat: encrypted payload too short")
	}
	scheme, payload := data[0], data[1:]

	switch scheme {
	case imgSchemeX25519:
		key, err := sharedKeyForContact(contact)
		if err != nil {
			return nil, fmt.Errorf("chat: no X25519 key for %q: %w", contact, err)
		}
		sess, err := audio.NewSharedSession(key)
		if err != nil {
			return nil, fmt.Errorf("chat: x25519 session: %w", err)
		}
		return sess.Open(payload)

	case imgSchemeRSA:
		priv, err := keys.LoadPrivateKey()
		if err != nil {
			return nil, fmt.Errorf("chat: load private key: %w", err)
		}
		return keys.DecryptBytes(payload, priv)

	default:
		return nil, fmt.Errorf("chat: unknown image scheme 0x%02x", scheme)
	}
}

// ── PNG container ─────────────────────────────────────────────────────────────

// packIntoPNG stores data as RGBA pixel values inside a valid PNG image.
//
// Pixel layout (big-endian):
//
//	bytes 0–3 : uint32 length of data
//	bytes 4…  : data bytes
//	remainder : zero padding
//
// Width is fixed at 64 pixels (= 256 bytes per row at 4 bytes/pixel).
func packIntoPNG(data []byte) ([]byte, error) {
	const width = 64
	total := 4 + len(data)
	height := (total + width*4 - 1) / (width * 4)
	if height < 1 {
		height = 1
	}

	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	binary.BigEndian.PutUint32(img.Pix[0:4], uint32(len(data)))
	copy(img.Pix[4:], data)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("chat: pack PNG: %w", err)
	}
	return buf.Bytes(), nil
}

// unpackFromPNG extracts data previously packed by packIntoPNG.
func unpackFromPNG(pngData []byte) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return nil, fmt.Errorf("chat: unpack PNG decode: %w", err)
	}

	nrgba := toNRGBA(decoded)
	if len(nrgba.Pix) < 4 {
		return nil, fmt.Errorf("chat: unpack PNG: image too small")
	}

	n := int(binary.BigEndian.Uint32(nrgba.Pix[0:4]))
	if n < 0 || 4+n > len(nrgba.Pix) {
		return nil, fmt.Errorf("chat: unpack PNG: declared length %d exceeds pixel buffer %d", n, len(nrgba.Pix)-4)
	}
	// Return a copy so the caller doesn't hold a reference to the image backing array.
	out := make([]byte, n)
	copy(out, nrgba.Pix[4:4+n])
	return out, nil
}

// toNRGBA converts any image.Image to *image.NRGBA so we can access raw pixels.
func toNRGBA(src image.Image) *image.NRGBA {
	if n, ok := src.(*image.NRGBA); ok {
		return n
	}
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	draw.Draw(dst, b, src, b.Min, draw.Src)
	return dst
}

// SniffExtension returns the likely file extension for raw image bytes.
// Returns ".png", ".jpg", or ".bin" as a fallback.
func SniffExtension(data []byte) string {
	if len(data) >= 4 && data[0] == 0x89 && data[1] == 'P' && data[2] == 'N' && data[3] == 'G' {
		return ".png"
	}
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xd8 {
		return ".jpg"
	}
	if len(data) >= 6 && string(data[:6]) == "GIF87a" || len(data) >= 6 && string(data[:6]) == "GIF89a" {
		return ".gif"
	}
	if len(data) >= 4 && string(data[:4]) == "RIFF" {
		return ".webp"
	}
	return ".bin"
}
