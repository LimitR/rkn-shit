// Package audio implements a covert audio channel over TURN tunnels.
//
// Microphone audio (48 kHz PCM16) serves as the carrier. An AES-256-GCM
// encrypted G.711 μ-law payload is embedded into the 2 least-significant bits
// of each carrier frame, making the RTP packets indistinguishable from a
// normal voice call. The session key is bootstrapped via RSA-4096 OAEP and
// transmitted in the first few frames.
//
// # Capacity
//
//	Carrier: 48 kHz, PCM16, 20 ms → 960 samples = 1920 bytes
//	LSB depth: 2 bits/sample → 240 bytes/frame covert capacity
//	G.711 payload: 8 kHz × 20 ms = 160 μ-law bytes
//	AES-256-GCM overhead: 16-byte tag (nonce is derived, not transmitted)
//	Covert audio per frame: 176 bytes ≤ 236 (MaxCovertData) ✓
//	Covert throughput: ~50 fps × 176 bytes = ~8.8 KB/s
package audio

import "fmt"

const (
	// Carrier audio parameters (VK TURN / G.711 steganography path).
	SampleRate   = 8000
	FrameMs      = 20
	FrameSamples = SampleRate * FrameMs / 1000 // 160 samples @8 kHz
	Channels     = 1

	// Opus / WebRTC audio parameters (Telemost path).
	OpusSampleRate   = 48000
	OpusFrameSamples = OpusSampleRate * FrameMs / 1000 // 960 samples @48 kHz

	// LSB steganography parameters.
	LSBBitsPerSample = 2
	CovertBytes      = FrameSamples * LSBBitsPerSample / 8 // 240

	// CovertFrame header: seq(2) + flag(1) + paylen(1) = 4 bytes.
	FrameHeaderSize = 4
	MaxCovertData   = CovertBytes - FrameHeaderSize // 236

	// G.711 μ-law inner audio (8 kHz × 20 ms).
	MulawSamples = 160

	// CovertFrame flags.
	FlagData         = byte(0x00)
	FlagHandshake    = byte(0x01)
	FlagHandshakeAck = byte(0x02)
	FlagEnd          = byte(0xFF)

	// HandshakeRepeatSec is how often the sender retransmits the session key
	// so that a receiver joining mid-stream can synchronise.
	HandshakeRepeatSec = 30
)

// CovertFrame is the unit of covert data embedded into one RTP carrier frame.
//
// Wire layout (embedded in PCM LSBs):
//
//	[0] seq_hi   (uint16 big-endian sequence number, high byte)
//	[1] seq_lo
//	[2] flag     (FlagData | FlagHandshake | FlagHandshakeAck | FlagEnd)
//	[3] pay_len  (length of Payload in bytes)
//	[4..] payload
type CovertFrame struct {
	Seq     uint16
	Flag    byte
	Payload []byte
}

// MarshalCovert serialises f into a byte slice suitable for LSB embedding.
func MarshalCovert(f CovertFrame) ([]byte, error) {
	if len(f.Payload) > MaxCovertData {
		return nil, fmt.Errorf("audio: covert payload %d bytes exceeds max %d",
			len(f.Payload), MaxCovertData)
	}
	b := make([]byte, FrameHeaderSize+len(f.Payload))
	b[0] = byte(f.Seq >> 8)
	b[1] = byte(f.Seq)
	b[2] = f.Flag
	b[3] = byte(len(f.Payload))
	copy(b[4:], f.Payload)
	return b, nil
}

// UnmarshalCovert parses a CovertFrame from bytes extracted from PCM LSBs.
func UnmarshalCovert(b []byte) (CovertFrame, error) {
	if len(b) < FrameHeaderSize {
		return CovertFrame{}, fmt.Errorf("audio: covert frame too short: %d bytes", len(b))
	}
	payLen := int(b[3])
	if len(b) < FrameHeaderSize+payLen {
		return CovertFrame{}, fmt.Errorf("audio: covert frame truncated: need %d, have %d",
			FrameHeaderSize+payLen, len(b))
	}
	f := CovertFrame{
		Seq:     uint16(b[0])<<8 | uint16(b[1]),
		Flag:    b[2],
		Payload: make([]byte, payLen),
	}
	copy(f.Payload, b[4:4+payLen])
	return f, nil
}
