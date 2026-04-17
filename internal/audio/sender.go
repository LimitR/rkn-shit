package audio

import (
	"context"
	"fmt"
	"log"
	"net"
	"time"

	"rknshit-phone/internal/audio/connector"
)

// SenderConfig holds all parameters for RunSender.
type SenderConfig struct {
	Connector      connector.TURNConnector
	PeerAddr       string // receiver's publicly reachable UDP address (ip:port)
	ReceiverPubPEM string // receiver's RSA public key PEM
}

// RunSender is the top-level sender loop (TURN/RTP path).
func RunSender(ctx context.Context, cfg SenderConfig) error {
	relayConn, relayAddr, err := cfg.Connector.Dial(ctx)
	if err != nil {
		return fmt.Errorf("sender: TURN dial: %w", err)
	}
	fmt.Printf("relay address: %s\n", relayAddr)

	peerUDP, err := net.ResolveUDPAddr("udp", cfg.PeerAddr)
	if err != nil {
		return fmt.Errorf("sender: resolve peer %q: %w", cfg.PeerAddr, err)
	}
	rtpSender := NewRTPSender(relayConn, peerUDP)

	session, err := runHandshake(ctx, relayConn, rtpSender, cfg.ReceiverPubPEM)
	if err != nil {
		return fmt.Errorf("sender: handshake: %w", err)
	}

	mic, err := OpenMicrophone()
	if err != nil {
		return fmt.Errorf("sender: microphone: %w", err)
	}
	defer mic.Close()

	var seq uint16
	refreshTicker := time.NewTicker(HandshakeRepeatSec * time.Second)
	defer refreshTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			sendEndFrame(rtpSender, seq) //nolint:errcheck
			return nil
		case <-refreshTicker.C:
			newSession, err := runHandshake(ctx, relayConn, rtpSender, cfg.ReceiverPubPEM)
			if err != nil {
				log.Printf("sender: key refresh failed: %v", err)
			} else {
				session = newSession
				seq = 0
			}
		default:
		}

		pcm, err := mic.ReadFrame()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("sender: mic: %w", err)
		}

		if err := streamFrame(rtpSender, session, pcm, seq); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("sender: frame %d: %v", seq, err)
		}
		seq++
	}
}

// RunHandshake is the exported version of runHandshake, used by the call pipeline.
func RunHandshake(ctx context.Context, relayConn net.PacketConn, sender *RTPSender, receiverPub string) (*Session, error) {
	return runHandshake(ctx, relayConn, sender, receiverPub)
}

// StreamFrame is the exported version of streamFrame, used by the call pipeline.
func StreamFrame(sender *RTPSender, session *Session, pcm []int16, seq uint16) error {
	return streamFrame(sender, session, pcm, seq)
}

func runHandshake(ctx context.Context, relayConn net.PacketConn, sender *RTPSender, receiverPub string) (*Session, error) {
	session, token, err := NewSession(receiverPub)
	if err != nil {
		return nil, err
	}

	const fragHdr = 2
	chunkSize := MaxCovertData - fragHdr
	tokenBytes := []byte(token)
	total := (len(tokenBytes) + chunkSize - 1) / chunkSize
	if total > 255 {
		return nil, fmt.Errorf("session token requires %d fragments, max 255", total)
	}

	for i := 0; i < total; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		start := i * chunkSize
		end := start + chunkSize
		if end > len(tokenBytes) {
			end = len(tokenBytes)
		}
		payload := make([]byte, fragHdr+end-start)
		payload[0] = byte(i)
		payload[1] = byte(total)
		copy(payload[2:], tokenBytes[start:end])

		cf, err := MarshalCovert(CovertFrame{
			Seq:     uint16(i),
			Flag:    FlagHandshake,
			Payload: payload,
		})
		if err != nil {
			return nil, err
		}
		pcm := make([]int16, FrameSamples)
		if err := EmbedLSB(pcm, cf); err != nil {
			return nil, err
		}
		if err := sender.SendPCM(pcm); err != nil {
			return nil, err
		}
	}

	ackCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	relayConn.SetReadDeadline(time.Now().Add(10 * time.Second)) //nolint:errcheck
	defer relayConn.SetReadDeadline(time.Time{})                //nolint:errcheck

	buf := make([]byte, 4096)
	for {
		select {
		case <-ackCtx.Done():
			return nil, fmt.Errorf("timeout waiting for handshake ACK")
		default:
		}

		n, _, err := relayConn.ReadFrom(buf)
		if err != nil {
			if ackCtx.Err() != nil {
				return nil, fmt.Errorf("timeout waiting for handshake ACK")
			}
			continue
		}

		samples, err := parsePCM(buf[:n])
		if err != nil {
			continue
		}
		hdr, err := ExtractLSB(samples, FrameHeaderSize)
		if err != nil {
			continue
		}
		if len(hdr) >= 3 && hdr[2] == FlagHandshakeAck {
			return session, nil
		}
	}
}

func streamFrame(sender *RTPSender, session *Session, pcm []int16, seq uint16) error {
	downsampled := Downsample48To8(pcm)
	mulaw := EncodeUlaw(downsampled)

	ct, err := session.Encrypt(seq, mulaw)
	if err != nil {
		return err
	}

	cf, err := MarshalCovert(CovertFrame{
		Seq:     seq,
		Flag:    FlagData,
		Payload: ct,
	})
	if err != nil {
		return err
	}

	if err := EmbedLSB(pcm, cf); err != nil {
		return err
	}
	return sender.SendPCM(pcm)
}

func sendEndFrame(sender *RTPSender, seq uint16) error {
	cf, err := MarshalCovert(CovertFrame{Seq: seq, Flag: FlagEnd})
	if err != nil {
		return err
	}
	pcm := make([]int16, FrameSamples)
	if err := EmbedLSB(pcm, cf); err != nil {
		return err
	}
	return sender.SendPCM(pcm)
}
