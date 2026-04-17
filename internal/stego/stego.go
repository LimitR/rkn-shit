// Package stego implements LSB (Least Significant Bit) steganography for PNG images.
//
// Messages are spread across pixels using a Fisher-Yates shuffle.
// The spread seed is either a fixed constant (no-key mode) or derived from a
// 32-byte symmetric key via HMAC-SHA256 (keyed mode).
// In keyed mode the message payload is also encrypted with AES-256-GCM using
// the same key, so an observer who extracts the LSBs still sees only ciphertext.
//
// Both sender and receiver must have the same 32-byte key to encode and decode.
// Derive the key from an X25519 ECDH exchange: keys.DeriveSharedKey(myPriv, theirPub).
package stego

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	mrand "math/rand"
)

const defaultSpreadSeed uint64 = 0x5374656761303031 // "Stego001"

// EncodePNGStream reads a PNG from r, hides message in the LSBs, writes PNG to w.
// key must be nil (plaintext) or exactly 32 bytes (AES-256-GCM encrypted).
func EncodePNGStream(r io.Reader, w io.Writer, message string, key []byte) error {
	src, err := png.Decode(r)
	if err != nil {
		return fmt.Errorf("stego: decode PNG: %w", err)
	}
	out, err := EncodeImage(src, message, key)
	if err != nil {
		return err
	}
	if err := png.Encode(w, out); err != nil {
		return fmt.Errorf("stego: encode PNG: %w", err)
	}
	return nil
}

// DecodePNGStream reads a PNG from r and extracts the hidden message.
// key must be nil or the same 32-byte key used during encoding.
func DecodePNGStream(r io.Reader, key []byte) (string, error) {
	src, err := png.Decode(r)
	if err != nil {
		return "", fmt.Errorf("stego: decode PNG: %w", err)
	}
	return DecodeImage(src, key)
}

// EncodeImage hides message in the LSBs of src and returns the modified image.
func EncodeImage(src image.Image, message string, key []byte) (image.Image, error) {
	if len(key) != 0 && len(key) != 32 {
		return nil, fmt.Errorf("stego: key must be nil or 32 bytes, got %d", len(key))
	}

	bounds := src.Bounds()
	w, h := bounds.Max.X, bounds.Max.Y
	capacity := (w * h * 3) / 8 // bytes

	var payload []byte
	seed := spreadSeed(key)

	if len(key) == 0 {
		// Plaintext mode: [4-byte len][message]
		msg := []byte(message)
		payload = make([]byte, 4+len(msg))
		binary.BigEndian.PutUint32(payload[:4], uint32(len(msg)))
		copy(payload[4:], msg)
	} else {
		// Encrypted mode: [4-byte ct-len][AES-GCM ciphertext]
		// Ciphertext already includes a prepended 12-byte random nonce.
		ct, err := encryptAES(key, []byte(message))
		if err != nil {
			return nil, fmt.Errorf("stego: encrypt: %w", err)
		}
		payload = make([]byte, 4+len(ct))
		binary.BigEndian.PutUint32(payload[:4], uint32(len(ct)))
		copy(payload[4:], ct)
	}

	if len(payload) > capacity {
		return nil, fmt.Errorf("stego: payload too large: need %d bytes, image capacity %d", len(payload), capacity)
	}

	order := spreadOrder(w, h, seed)
	out := image.NewNRGBA(bounds)
	copyPixels(out, src)
	writeBits(out, order, toBits(payload))
	return out, nil
}

// DecodeImage extracts a hidden message from src.
func DecodeImage(src image.Image, key []byte) (string, error) {
	if len(key) != 0 && len(key) != 32 {
		return "", fmt.Errorf("stego: key must be nil or 32 bytes, got %d", len(key))
	}

	bounds := src.Bounds()
	w, h := bounds.Max.X, bounds.Max.Y
	seed := spreadSeed(key)
	order := spreadOrder(w, h, seed)

	readN := func(offsetBits, n int) []byte {
		return fromBits(readBits(src, order[offsetBits:offsetBits+n*8]))
	}

	if (w*h*3)/8 < 4 {
		return "", fmt.Errorf("stego: image too small")
	}

	lenBytes := readN(0, 4)
	dataLen := int(binary.BigEndian.Uint32(lenBytes))
	if dataLen <= 0 || dataLen > (w*h*3)/8-4 {
		return "", fmt.Errorf("stego: no hidden message found (decoded length %d)", dataLen)
	}

	data := readN(4*8, dataLen)

	if len(key) == 0 {
		return string(data), nil
	}

	plain, err := decryptAES(key, data)
	if err != nil {
		return "", fmt.Errorf("stego: decrypt: %w", err)
	}
	return string(plain), nil
}

// ── internal ──────────────────────────────────────────────────────────────────

// spreadSeed derives the Fisher-Yates seed.
// No key → fixed constant so anyone can decode (but content may be encrypted).
// With key → HMAC-SHA256(key, info)[:8] so only key holders know which pixels.
func spreadSeed(key []byte) uint64 {
	if len(key) == 0 {
		return defaultSpreadSeed
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("rknshit-stego-spread-v1"))
	b := mac.Sum(nil)
	return binary.LittleEndian.Uint64(b[:8])
}

func spreadOrder(w, h int, seed uint64) []int {
	total := w * h * 3
	order := make([]int, total)
	for i := range order {
		order[i] = i
	}
	rng := mrand.New(mrand.NewSource(int64(seed))) //nolint:gosec
	for i := total - 1; i > 0; i-- {
		j := rng.Intn(i + 1)
		order[i], order[j] = order[j], order[i]
	}
	return order
}

func toBits(data []byte) []uint8 {
	bits := make([]uint8, len(data)*8)
	for i, b := range data {
		for bit := 0; bit < 8; bit++ {
			bits[i*8+bit] = (b >> uint(7-bit)) & 1
		}
	}
	return bits
}

func fromBits(bits []uint8) []byte {
	out := make([]byte, len(bits)/8)
	for i := range out {
		for bit := 0; bit < 8; bit++ {
			out[i] |= bits[i*8+bit] << uint(7-bit)
		}
	}
	return out
}

func copyPixels(out *image.NRGBA, src image.Image) {
	b := src.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bb, a := src.At(x, y).RGBA()
			out.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r >> 8), G: uint8(g >> 8),
				B: uint8(bb >> 8), A: uint8(a >> 8),
			})
		}
	}
}

func writeBits(out *image.NRGBA, order []int, bits []uint8) {
	w := out.Bounds().Max.X
	for i, slot := range order[:len(bits)] {
		px := slot / 3
		ch := slot % 3
		x, y := px%w, px/w
		c := out.NRGBAAt(x, y)
		bit := bits[i] & 1
		switch ch {
		case 0:
			c.R = (c.R &^ 1) | bit
		case 1:
			c.G = (c.G &^ 1) | bit
		case 2:
			c.B = (c.B &^ 1) | bit
		}
		out.SetNRGBA(x, y, c)
	}
}

func readBits(src image.Image, order []int) []uint8 {
	w := src.Bounds().Max.X
	bits := make([]uint8, len(order))
	for i, slot := range order {
		px := slot / 3
		ch := slot % 3
		x, y := px%w, px/w
		r, g, b, _ := src.At(x, y).RGBA()
		var val uint8
		switch ch {
		case 0:
			val = uint8(r >> 8)
		case 1:
			val = uint8(g >> 8)
		case 2:
			val = uint8(b >> 8)
		}
		bits[i] = val & 1
	}
	return bits
}

// encryptAES encrypts plaintext with AES-256-GCM.
// Output: [12-byte random nonce][ciphertext][16-byte GCM tag].
func encryptAES(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := crand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

func decryptAES(key, data []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(data) < ns {
		return nil, fmt.Errorf("ciphertext too short")
	}
	plain, err := gcm.Open(nil, data[:ns], data[ns:], nil)
	if err != nil {
		return nil, fmt.Errorf("authentication failed — wrong key?")
	}
	return plain, nil
}
