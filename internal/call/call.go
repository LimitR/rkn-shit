// Package call orchestrates covert audio calls using VK (TURN/RTP) or
// Yandex Telemost (WebRTC data channel) as the transport.
package call

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"rknshit-phone/internal/audio"
	"rknshit-phone/internal/audio/connector/telemost"
	"rknshit-phone/internal/audio/connector/vk"
)

// Mode identifies the user's role in the call.
type Mode string

const (
	ModeCaller   Mode = "caller"
	ModeReceiver Mode = "receiver"
)

// Config holds all parameters for Run.
type Config struct {
	// Telemost path: SharedKey is derived from X25519 ECDH; no caller/receiver
	// distinction — both parties run identically and can hear each other.
	SharedKey []byte // 32-byte AES-256-GCM key from DeriveSharedKey()

	// VK TURN path (legacy RSA session-key exchange)
	Mode           Mode
	Link           string // VK or Telemost URL
	ReceiverPubPEM string // caller mode: receiver's RSA public key PEM
	OwnPrivPEM     string // receiver mode: own RSA private key PEM
	PeerCode       string // VK caller mode: receiver's ip:port
	Port           string // VK receiver mode: listen port (default "7000")

	// Muted is an optional atomic flag; when true the mic is silenced.
	// The UI owns this value and toggles it via Store(); Run reads it per-frame.
	Muted *atomic.Bool

	// OnMicError, if set, is called once when the microphone cannot be opened.
	// The call continues — comfort-noise frames are sent instead of real audio.
	OnMicError func(error)
}

// Event is a status update sent by Run.
type Event struct {
	State string // "connecting" | "waiting" | "handshaking" | "streaming" | "ended" | "error"
	Code  string // receiver mode: public ip:port to share with caller
	Msg   string // human-readable detail
}

// Run executes the call pipeline and sends events on eventC.
// Cancel ctx to hang up. Returns nil if the call ended normally.
func Run(ctx context.Context, cfg Config, eventC chan<- Event) error {
	send := func(e Event) {
		select {
		case eventC <- e:
		default:
		}
	}

	if cfg.Link != "" && strings.Contains(cfg.Link, "telemost.yandex") {
		return runWebRTC(ctx, cfg, send)
	}
	if cfg.Mode == ModeCaller {
		return runTURNCaller(ctx, cfg, send)
	}
	return runTURNReceiver(ctx, cfg, send)
}

// ── WebRTC pipeline (Telemost) ────────────────────────────────────────────────
//
// Symmetric: both parties join the same Telemost room and exchange plain Opus
// audio over WebRTC. No encryption — plain audio for testing connectivity.

func runWebRTC(ctx context.Context, cfg Config, send func(Event)) error {
	// Opus encoder: 48 kHz, mono, voice optimised.
	enc, err := audio.NewOpusEncoder()
	if err != nil {
		send(Event{State: "error", Msg: "opus encoder: " + err.Error()})
		return fmt.Errorf("opus encoder: %w", err)
	}
	// Opus decoder: always output mono 48 kHz regardless of sender channel count.
	dec, err := audio.NewOpusDecoder()
	if err != nil {
		send(Event{State: "error", Msg: "opus decoder: " + err.Error()})
		return fmt.Errorf("opus decoder: %w", err)
	}

	// Optional AES-256-GCM encryption derived from X25519 ECDH shared key.
	// If SharedKey is nil, plain Opus is sent (useful for trusted networks or
	// initial connectivity testing). If set, every Opus frame is wrapped with
	// a fresh 12-byte random nonce: [nonce(12) | ciphertext | GCM-tag(16)].
	var sharedSess *audio.SharedSession
	if len(cfg.SharedKey) == 32 {
		sharedSess, err = audio.NewSharedSession(cfg.SharedKey)
		if err != nil {
			send(Event{State: "error", Msg: "encryption init: " + err.Error()})
			return fmt.Errorf("encryption init: %w", err)
		}
		log.Printf("call: AES-256-GCM encryption enabled (X25519 ECDH key)")
	} else {
		log.Printf("call: no encryption — plain Opus")
	}

	// Open hardware resources once; reuse across reconnections.
	speaker, err := audio.OpenSpeaker()
	if err != nil {
		send(Event{State: "error", Msg: "speaker: " + err.Error()})
		return err
	}
	defer speaker.Close()

	// Open microphone — RECORD_AUDIO was already requested at app startup
	// (ui/app.go SetOnStarted). Retry for up to ~20 s to give the user time
	// to tap "Allow" on the permission dialog.
	log.Printf("call: waiting for microphone permission...")
	mic, err := audio.OpenMicrophone()
	if err != nil {
		for i := 0; i < 10 && err != nil; i++ {
			time.Sleep(2 * time.Second)
			mic, err = audio.OpenMicrophone()
		}
	}
	if err != nil {
		log.Printf("call: mic unavailable: %v", err)
		if cfg.OnMicError != nil {
			cfg.OnMicError(err)
		}
		// mic == nil; micLoop sends comfort-noise frames instead of real audio.
	} else {
		defer mic.Close()
	}

	var aesFailCount int64 // rate-limiter for decrypt failure log

	encBuf := make([]byte, 4000) // reused for Opus encode output

	// Pool of PCM decode buffers — reused across SetOnAudio callbacks to reduce GC.
	decodePCMPool := &sync.Pool{New: func() any {
		b := make([]int16, audio.OpusFrameSamples)
		return b
	}}

	// ── Reconnection loop ─────────────────────────────────────────────────────
	backoff := 2 * time.Second
	for {
		if ctx.Err() != nil {
			return nil
		}

		send(Event{State: "connecting"})
		log.Printf("call: joining Telemost (next backoff %s)", backoff)

		tc := telemost.New(cfg.Link)
		sess, err := tc.Join(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			log.Printf("call: join failed: %v — retry in %s", err, backoff)
			send(Event{State: "connecting", Msg: fmt.Sprintf("Reconnecting in %s…", backoff)})
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(backoff):
			}
			if backoff < 30*time.Second {
				backoff *= 2
			}
			continue
		}
		backoff = 2 * time.Second

		// Wire incoming audio payload → [decrypt] → Opus decode → speaker.
		// Allocate a fresh PCM buffer per callback invocation — avoids data races
		// when multiple audio tracks arrive concurrently (e.g. multiple participants).
		sess.SetOnAudio(func(payload []byte) {
			plain := payload
			if sharedSess != nil {
				var err error
				plain, err = sharedSess.Open(payload)
				if err != nil {
					// Wrong key or unencrypted peer (e.g. browser client).
					n := atomic.AddInt64(&aesFailCount, 1)
					if n == 1 || n%50 == 0 {
						log.Printf("call: audio decrypt failed (count=%d) — peer may be browser/unencrypted", n)
					}
					if n == 50 {
						// Sustained failure: warn the user visibly.
						send(Event{
							State: "streaming",
							Msg:   "Peer sends plain audio — disable encryption or use the app on both sides",
						})
					}
					return
				}
			}
			pcm := decodePCMPool.Get().([]int16)
			defer decodePCMPool.Put(pcm) //nolint:staticcheck
			n, err := dec.Decode(plain, pcm)
			if err != nil {
				log.Printf("call: opus decode: %v", err)
				return
			}
			if err := speaker.WriteFrame(pcm[:n]); err != nil {
				log.Printf("call: speaker write: %v", err)
			}
		})

		send(Event{State: "streaming"})

		// Mic send loop.
		frameCount := 0
	micLoop:
		for {
			select {
			case <-ctx.Done():
				sess.Close()
				return nil
			case <-sess.Done():
				log.Printf("call: session dropped — reconnecting in %s", backoff)
				break micLoop
			default:
			}

			// No microphone: send comfort-noise to keep the stream alive.
			if mic == nil {
				log.Println("!!! No set microphone")
				_ = sess.SendAudio([]byte{0xf8, 0xff, 0xfe})
				time.Sleep(audio.FrameMs * time.Millisecond)
				continue
			}

			pcm, err := mic.ReadFrame()
			if err != nil {
				log.Printf("call: mic read: %v", err)
				time.Sleep(audio.FrameMs * time.Millisecond)
				continue
			}

			// Muted: send Opus comfort-noise so stream continuity is maintained.
			if cfg.Muted != nil && cfg.Muted.Load() {
				_ = sess.SendAudio([]byte{0xf8, 0xff, 0xfe})
				continue
			}

			n, err := enc.Encode(pcm, encBuf)
			if err != nil {
				log.Printf("call: opus encode: %v", err)
				continue
			}

			out := encBuf[:n]
			if sharedSess != nil {
				out, err = sharedSess.Seal(out)
				if err != nil {
					log.Printf("call: seal: %v", err)
					continue
				}
			}

			//buf := make([]byte, len(pcm))

			//shit(pcm, buf)

			if err := sess.SendAudio(out); err != nil {
				log.Printf("call: send audio: %v", err)
			}

			frameCount++
			if frameCount%250 == 0 {
				log.Printf("call: sent %d audio frames (~%d seconds)",
					frameCount, frameCount*20/1000)
			}
			time.Sleep(audio.FrameMs * time.Millisecond)

		}

		sess.Close()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
	}
}

func shit(in []int16, out []byte) {
	for i, n := range in {
		out[i] = byte(n)
	}
}

// ── TURN caller pipeline (VK) ─────────────────────────────────────────────────

func runTURNCaller(ctx context.Context, cfg Config, send func(Event)) error {
	if cfg.PeerCode == "" {
		return fmt.Errorf("peer code (receiver relay address) is required in caller mode")
	}

	send(Event{State: "connecting"})

	relayConn, relayAddr, err := vk.New(cfg.Link).Dial(ctx)
	if err != nil {
		send(Event{State: "error", Msg: "TURN dial: " + err.Error()})
		return err
	}

	peerUDP, err := net.ResolveUDPAddr("udp", cfg.PeerCode)
	if err != nil {
		send(Event{State: "error", Msg: "invalid peer code: " + err.Error()})
		return err
	}
	rtpSender := audio.NewRTPSender(relayConn, peerUDP)

	send(Event{State: "handshaking", Msg: relayAddr})

	// Initial handshake: runs before receive loop starts, no race.
	session, err := audio.RunHandshake(ctx, relayConn, rtpSender, cfg.ReceiverPubPEM)
	if err != nil {
		send(Event{State: "error", Msg: "handshake: " + err.Error()})
		return err
	}
	send(Event{State: "streaming"})

	// ackC receives a signal when a HandshakeAck arrives in the receive loop.
	// Used by key refresh to know when the receiver has accepted the new key.
	ackC := make(chan struct{}, 1)

	// sessionMu protects currentSession and seq between the mic loop and the
	// receive loop (which may update session on key refresh ACK).
	var (
		sessionMu      sync.Mutex
		currentSession = session
		seq            uint16
	)

	speaker, speakerErr := audio.OpenSpeaker()
	if speakerErr != nil {
		log.Printf("call: caller: speaker: %v", speakerErr)
	}

	// Single receive loop — dispatches ACKs and incoming audio.
	// This avoids the race between a key-refresh handshake reader and the
	// audio reader competing over the same PacketConn.
	recvBuf := make([]byte, 4096)
	go func() {
		if speaker != nil {
			defer speaker.Close()
		}
		for {
			n, _, err := relayConn.ReadFrom(recvBuf)
			if err != nil {
				return // conn closed (ctx cancelled)
			}
			data := make([]byte, n)
			copy(data, recvBuf[:n])

			samples, err := audio.ParseRTPPCM(data)
			if err != nil {
				continue
			}
			hdr, err := audio.ExtractLSB(samples, audio.FrameHeaderSize)
			if err != nil || len(hdr) < 4 {
				continue
			}

			flag := hdr[2]
			payLen := int(hdr[3])

			switch flag {
			case audio.FlagHandshakeAck:
				select {
				case ackC <- struct{}{}:
				default:
				}

			case audio.FlagData:
				if speaker == nil || payLen == 0 {
					continue
				}
				raw, err := audio.ExtractLSB(samples, audio.FrameHeaderSize+payLen)
				if err != nil {
					continue
				}
				cf, err := audio.UnmarshalCovert(raw)
				if err != nil {
					continue
				}
				sessionMu.Lock()
				s := currentSession
				sessionMu.Unlock()
				mulaw, err := s.Decrypt(cf.Seq, cf.Payload)
				if err != nil {
					continue
				}
				pcm8k := audio.DecodeUlaw(mulaw)
				pcm48k := audio.Upsample8To48(pcm8k)
				speaker.WriteFrame(pcm48k) //nolint:errcheck
			}
		}
	}()

	mic, err := audio.OpenMicrophone()
	if err != nil {
		// Retry for up to ~3 s — permission dialog may still be pending.
		for i := 0; i < 6 && err != nil; i++ {
			time.Sleep(500 * time.Millisecond)
			mic, err = audio.OpenMicrophone()
		}
	}
	if err != nil {
		log.Printf("call: caller: mic unavailable: %v", err)
		if cfg.OnMicError != nil {
			cfg.OnMicError(err)
		}
		// mic == nil — silence frames are sent below to keep the stream alive.
	} else {
		defer mic.Close()
	}

	refreshTicker := time.NewTicker(audio.HandshakeRepeatSec * time.Second)
	defer refreshTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-refreshTicker.C:
			// Key refresh: send new session token; the receive loop above
			// will signal ackC when the receiver accepts it.
			newSess, newToken, err := audio.NewSession(cfg.ReceiverPubPEM)
			if err != nil {
				log.Printf("call: caller: key refresh: %v", err)
				break
			}
			if err := sendHandshakeFrags(rtpSender, newToken); err != nil {
				log.Printf("call: caller: key refresh send: %v", err)
				break
			}
			// Brief wait for ACK; if none, keep old session.
			select {
			case <-ackC:
				sessionMu.Lock()
				currentSession = newSess
				seq = 0
				sessionMu.Unlock()
			case <-time.After(5 * time.Second):
				log.Printf("call: caller: key refresh: no ACK, keeping old session")
			case <-ctx.Done():
				return nil
			}
		default:
		}

		var pcm []int16
		if mic == nil {
			// No microphone: send silence to keep the stream alive.
			pcm = make([]int16, audio.FrameSamples)
			time.Sleep(audio.FrameMs * time.Millisecond)
		} else {
			pcm, err = mic.ReadFrame()
			if err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return fmt.Errorf("mic: %w", err)
			}
		}

		sessionMu.Lock()
		s := currentSession
		sq := seq
		seq++
		sessionMu.Unlock()

		if err := audio.StreamFrame(rtpSender, s, pcm, sq); err != nil {
			log.Printf("call: caller: frame %d: %v", sq, err)
		}
	}
}

// sendHandshakeFrags sends session token fragments as CovertFrames over RTP.
func sendHandshakeFrags(sender *audio.RTPSender, token string) error {
	const fragHdr = 2
	chunkSize := audio.MaxCovertData - fragHdr
	tokenBytes := []byte(token)
	total := (len(tokenBytes) + chunkSize - 1) / chunkSize
	if total > 255 {
		return fmt.Errorf("token requires %d fragments, max 255", total)
	}
	for i := 0; i < total; i++ {
		start := i * chunkSize
		end := start + chunkSize
		if end > len(tokenBytes) {
			end = len(tokenBytes)
		}
		payload := make([]byte, fragHdr+end-start)
		payload[0] = byte(i)
		payload[1] = byte(total)
		copy(payload[2:], tokenBytes[start:end])

		cf, err := audio.MarshalCovert(audio.CovertFrame{
			Seq:     uint16(i),
			Flag:    audio.FlagHandshake,
			Payload: payload,
		})
		if err != nil {
			return err
		}
		pcm := make([]int16, audio.FrameSamples)
		if err := audio.EmbedLSB(pcm, cf); err != nil {
			return err
		}
		if err := sender.SendPCM(pcm); err != nil {
			return err
		}
	}
	return nil
}

// ── TURN receiver pipeline (VK) ───────────────────────────────────────────────

func runTURNReceiver(ctx context.Context, cfg Config, send func(Event)) error {
	port := cfg.Port
	if port == "" {
		port = "7000"
	}

	udpConn, err := net.ListenPacket("udp", "0.0.0.0:"+port)
	if err != nil {
		send(Event{State: "error", Msg: "listen UDP :" + port + ": " + err.Error()})
		return err
	}
	defer udpConn.Close()

	go func() {
		<-ctx.Done()
		udpConn.Close() //nolint:errcheck
	}()

	code, err := stunDiscover(udpConn)
	if err != nil {
		log.Printf("call: receiver: stun: %v — port only", err)
		code = "?:" + port
	}
	send(Event{State: "waiting", Code: code})

	speaker, err := audio.OpenSpeaker()
	if err != nil {
		send(Event{State: "error", Msg: "speaker: " + err.Error()})
		return err
	}
	defer speaker.Close()

	rtpRecv := audio.NewRTPReceiver(udpConn)

	var (
		session       *audio.Session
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
			log.Printf("call: receiver: recv: %v", err)
			continue
		}

		hdr, err := audio.ExtractLSB(samples, audio.FrameHeaderSize)
		if err != nil {
			continue
		}

		flag := hdr[2]
		payLen := int(hdr[3])

		var cf audio.CovertFrame
		if payLen > 0 {
			raw, err := audio.ExtractLSB(samples, audio.FrameHeaderSize+payLen)
			if err != nil {
				continue
			}
			cf, err = audio.UnmarshalCovert(raw)
			if err != nil {
				continue
			}
		} else {
			cf = audio.CovertFrame{
				Seq:  uint16(hdr[0])<<8 | uint16(hdr[1]),
				Flag: flag,
			}
		}

		switch flag {
		case audio.FlagHandshake:
			if session == nil {
				send(Event{State: "handshaking"})
			}
			senderAddr = from
			if err := collectHandshakeFrag(cf.Payload, &fragBuf, &totalFrags, &receivedFrags); err != nil {
				continue
			}
			if receivedFrags < totalFrags {
				continue
			}
			token := reassembleFrags(fragBuf)
			newSession, err := audio.SessionFromToken(token, cfg.OwnPrivPEM)
			if err != nil {
				log.Printf("call: receiver: session key: %v", err)
				fragBuf, totalFrags, receivedFrags = nil, 0, 0
				continue
			}
			session = newSession
			fragBuf, totalFrags, receivedFrags = nil, 0, 0
			send(Event{State: "streaming"})

			if senderAddr != nil {
				ackPkt, err := audio.BuildSilentRTP(audio.CovertFrame{Flag: audio.FlagHandshakeAck})
				if err == nil {
					udpConn.WriteTo(ackPkt, senderAddr) //nolint:errcheck
				}
			}

		case audio.FlagData:
			if session == nil || len(cf.Payload) == 0 {
				continue
			}
			mulaw, err := session.Decrypt(cf.Seq, cf.Payload)
			if err != nil {
				continue
			}
			pcm8k := audio.DecodeUlaw(mulaw)
			pcm48k := audio.Upsample8To48(pcm8k)
			if err := speaker.WriteFrame(pcm48k); err != nil {
				if ctx.Err() != nil {
					return nil
				}
			}

		case audio.FlagEnd:
			send(Event{State: "ended"})
			return nil
		}
	}
}

// ── STUN discovery ────────────────────────────────────────────────────────────

func stunDiscover(conn net.PacketConn) (string, error) {
	const stunServer = "stun.l.google.com:19302"
	stunAddr, err := net.ResolveUDPAddr("udp", stunServer)
	if err != nil {
		return "", fmt.Errorf("stun: resolve: %w", err)
	}

	txID := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, txID); err != nil {
		return "", fmt.Errorf("stun: txid: %w", err)
	}
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], 0x0001)
	binary.BigEndian.PutUint16(req[2:], 0)
	binary.BigEndian.PutUint32(req[4:], 0x2112A442)
	copy(req[8:], txID)

	if _, err := conn.WriteTo(req, stunAddr); err != nil {
		return "", fmt.Errorf("stun: write: %w", err)
	}

	buf := make([]byte, 512)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second)) //nolint:errcheck
	defer conn.SetReadDeadline(time.Time{})               //nolint:errcheck

	n, _, err := conn.ReadFrom(buf)
	if err != nil {
		return "", fmt.Errorf("stun: read: %w", err)
	}
	return parseSTUNAddr(buf[:n])
}

func parseSTUNAddr(data []byte) (string, error) {
	if len(data) < 20 {
		return "", fmt.Errorf("stun: response too short")
	}
	i := 20
	for i+4 <= len(data) {
		typ := binary.BigEndian.Uint16(data[i:])
		ln := int(binary.BigEndian.Uint16(data[i+2:]))
		i += 4
		if i+ln > len(data) {
			break
		}
		if typ == 0x0020 && ln >= 8 && data[i+1] == 0x01 {
			port := binary.BigEndian.Uint16(data[i+2:]) ^ 0x2112
			mc := [4]byte{0x21, 0x12, 0xA4, 0x42}
			ip := [4]byte{data[i+4] ^ mc[0], data[i+5] ^ mc[1], data[i+6] ^ mc[2], data[i+7] ^ mc[3]}
			return fmt.Sprintf("%d.%d.%d.%d:%d", ip[0], ip[1], ip[2], ip[3], port), nil
		}
		if typ == 0x0001 && ln >= 8 && data[i+1] == 0x01 {
			port := binary.BigEndian.Uint16(data[i+2:])
			ip := data[i+4 : i+8]
			return fmt.Sprintf("%d.%d.%d.%d:%d", ip[0], ip[1], ip[2], ip[3], port), nil
		}
		i += (ln + 3) &^ 3
	}
	return "", fmt.Errorf("stun: no address attribute in response")
}

// ── Handshake fragment helpers ────────────────────────────────────────────────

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
	var n int
	for _, f := range frags {
		n += len(f)
	}
	out := make([]byte, 0, n)
	for _, f := range frags {
		out = append(out, f...)
	}
	return string(out)
}
