package audio

import (
	"context"
	"fmt"
	"log"
	"net"
)

// ReceiverConfig holds all parameters for RunReceiver.
type ReceiverConfig struct {
	ListenAddr string // UDP address to bind on, e.g. "0.0.0.0:7000"
	OwnPrivPEM string // receiver's RSA private key PEM
}

// RunReceiver is the top-level receiver loop (TURN/RTP path).
func RunReceiver(ctx context.Context, cfg ReceiverConfig) error {
	conn, err := net.ListenPacket("udp", cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("receiver: listen %s: %w", cfg.ListenAddr, err)
	}
	defer conn.Close()

	go func() {
		<-ctx.Done()
		conn.Close() //nolint:errcheck
	}()

	speaker, err := OpenSpeaker()
	if err != nil {
		return fmt.Errorf("receiver: speaker: %w", err)
	}
	defer speaker.Close()

	rtpRecv := NewRTPReceiver(conn)

	var (
		session       *Session
		fragBuf       [][]byte
		totalFrags    int
		receivedFrags int
		senderAddr    net.Addr
	)

	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		samples, from, err := rtpRecv.RecvPCM()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("receiver: recv: %v", err)
			continue
		}

		hdr, err := ExtractLSB(samples, FrameHeaderSize)
		if err != nil {
			continue
		}

		flag := hdr[2]
		payLen := int(hdr[3])

		var cf CovertFrame
		if payLen > 0 {
			raw, err := ExtractLSB(samples, FrameHeaderSize+payLen)
			if err != nil {
				continue
			}
			cf, err = UnmarshalCovert(raw)
			if err != nil {
				continue
			}
		} else {
			cf = CovertFrame{
				Seq:  uint16(hdr[0])<<8 | uint16(hdr[1]),
				Flag: flag,
			}
		}

		switch flag {
		case FlagHandshake:
			senderAddr = from
			if err := collectHandshakeFrag(cf.Payload, &fragBuf, &totalFrags, &receivedFrags); err != nil {
				log.Printf("receiver: handshake frag: %v", err)
				continue
			}
			if receivedFrags < totalFrags {
				continue
			}
			token := reassembleFrags(fragBuf)
			newSession, err := SessionFromToken(token, cfg.OwnPrivPEM)
			if err != nil {
				log.Printf("receiver: session key: %v", err)
				fragBuf, totalFrags, receivedFrags = nil, 0, 0
				continue
			}
			session = newSession
			fragBuf, totalFrags, receivedFrags = nil, 0, 0

			if senderAddr != nil {
				ackPkt, err := BuildSilentRTP(CovertFrame{Flag: FlagHandshakeAck})
				if err == nil {
					conn.WriteTo(ackPkt, senderAddr) //nolint:errcheck
				}
			}

		case FlagData:
			if session == nil || len(cf.Payload) == 0 {
				continue
			}
			mulaw, err := session.Decrypt(cf.Seq, cf.Payload)
			if err != nil {
				log.Printf("receiver: decrypt seq %d: %v", cf.Seq, err)
				continue
			}
			pcm8k := DecodeUlaw(mulaw)
			pcm48k := Upsample8To48(pcm8k)
			if err := speaker.WriteFrame(pcm48k); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				log.Printf("receiver: speaker: %v", err)
			}

		case FlagEnd:
			return nil
		}
	}
}

func collectHandshakeFrag(payload []byte, fragBuf *[][]byte, total, received *int) error {
	if len(payload) < 2 {
		return fmt.Errorf("handshake fragment too short")
	}
	idx := int(payload[0])
	tot := int(payload[1])
	chunk := payload[2:]

	if *total == 0 {
		*total = tot
		*fragBuf = make([][]byte, tot)
		*received = 0
	} else if tot != *total {
		return fmt.Errorf("fragment total mismatch: got %d, expected %d", tot, *total)
	}

	if idx >= *total {
		return fmt.Errorf("fragment index %d out of range %d", idx, *total)
	}
	if (*fragBuf)[idx] == nil {
		(*fragBuf)[idx] = chunk
		(*received)++
	}
	return nil
}

func reassembleFrags(frags [][]byte) string {
	var total int
	for _, f := range frags {
		total += len(f)
	}
	out := make([]byte, 0, total)
	for _, f := range frags {
		out = append(out, f...)
	}
	return string(out)
}
