package audio

import (
	"fmt"
	"math/rand"
	"net"

	"github.com/pion/rtp"
)

const (
	rtpVersion     = 2
	rtpPayloadType = 96
)

// RTPSender wraps a PacketConn and sends PCM frames as RTP packets.
type RTPSender struct {
	conn      net.PacketConn
	peerAddr  net.Addr
	ssrc      uint32
	seq       uint16
	timestamp uint32
}

// NewRTPSender creates an RTPSender that writes to peerAddr via conn.
func NewRTPSender(conn net.PacketConn, peerAddr net.Addr) *RTPSender {
	return &RTPSender{
		conn:     conn,
		peerAddr: peerAddr,
		ssrc:     rand.Uint32(),
	}
}

// SendPCM encodes samples as a big-endian L16 RTP payload and writes it.
func (s *RTPSender) SendPCM(samples []int16) error {
	if len(samples) != FrameSamples {
		return fmt.Errorf("audio: rtp: expected %d samples, got %d", FrameSamples, len(samples))
	}

	payload := make([]byte, len(samples)*2)
	for i, v := range samples {
		payload[i*2] = byte(v >> 8)
		payload[i*2+1] = byte(v)
	}

	pkt := &rtp.Packet{
		Header: rtp.Header{
			Version:        rtpVersion,
			PayloadType:    rtpPayloadType,
			SequenceNumber: s.seq,
			Timestamp:      s.timestamp,
			SSRC:           s.ssrc,
		},
		Payload: payload,
	}
	raw, err := pkt.Marshal()
	if err != nil {
		return fmt.Errorf("audio: rtp: marshal: %w", err)
	}
	if _, err := s.conn.WriteTo(raw, s.peerAddr); err != nil {
		return fmt.Errorf("audio: rtp: write: %w", err)
	}
	s.seq++
	s.timestamp += FrameSamples
	return nil
}

// RTPReceiver reads RTP packets and decodes PCM frames.
type RTPReceiver struct {
	conn net.PacketConn
	buf  []byte
}

// NewRTPReceiver creates an RTPReceiver reading from conn.
func NewRTPReceiver(conn net.PacketConn) *RTPReceiver {
	return &RTPReceiver{conn: conn, buf: make([]byte, 4096)}
}

// RecvPCM reads the next RTP packet and returns the decoded PCM samples and source address.
func (r *RTPReceiver) RecvPCM() ([]int16, net.Addr, error) {
	n, addr, err := r.conn.ReadFrom(r.buf)
	if err != nil {
		return nil, nil, fmt.Errorf("audio: rtp: read: %w", err)
	}
	samples, err := parsePCM(r.buf[:n])
	if err != nil {
		return nil, addr, err
	}
	return samples, addr, nil
}

// ParseRTPPCM decodes raw bytes as an RTP packet and returns PCM samples.
func ParseRTPPCM(data []byte) ([]int16, error) { return parsePCM(data) }

func parsePCM(data []byte) ([]int16, error) {
	var pkt rtp.Packet
	if err := pkt.Unmarshal(data); err != nil {
		return nil, fmt.Errorf("audio: rtp: unmarshal: %w", err)
	}
	payload := pkt.Payload
	if len(payload)%2 != 0 {
		return nil, fmt.Errorf("audio: rtp: odd payload length %d", len(payload))
	}
	samples := make([]int16, len(payload)/2)
	for i := range samples {
		samples[i] = int16(payload[i*2])<<8 | int16(payload[i*2+1])
	}
	return samples, nil
}

// BuildSilentRTP creates an RTP packet carrying silent PCM with the given
// covert payload embedded in LSBs.
func BuildSilentRTP(cf CovertFrame) ([]byte, error) {
	raw, err := MarshalCovert(cf)
	if err != nil {
		return nil, err
	}
	pcm := make([]int16, FrameSamples)
	if err := EmbedLSB(pcm, raw); err != nil {
		return nil, err
	}
	payload := make([]byte, FrameSamples*2)
	for i, v := range pcm {
		payload[i*2] = byte(v >> 8)
		payload[i*2+1] = byte(v)
	}
	pkt := &rtp.Packet{
		Header: rtp.Header{
			Version:     rtpVersion,
			PayloadType: rtpPayloadType,
			SSRC:        rand.Uint32(),
		},
		Payload: payload,
	}
	return pkt.Marshal()
}
