package telemost

// webrtc.go — joins a Yandex Telemost conference as a real WebRTC participant
// and exposes a bidirectional data channel for the covert audio pipeline.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	webrtcLib "github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"

	"rknshit-phone/internal/audio/connector"
)

// Join implements connector.WebRTCConnector.
// Join implements connector.WebRTCConnector.
// It blocks until the publisher ICE connection is established (or ctx is
// cancelled / an error occurs). The readLoop and pingLoop run as background
// goroutines for the lifetime of the session.
func (c *Connector) Join(ctx context.Context) (connector.WebRTCSession, error) {
	conf, err := fetchConference(ctx, c.link)
	if err != nil {
		return nil, fmt.Errorf("telemost: join: conference API: %w", err)
	}

	wsHeader := http.Header{}
	wsHeader.Set("Origin", "https://telemost.yandex.ru")
	wsHeader.Set("User-Agent", userAgent)

	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	wsConn, _, err := dialer.DialContext(ctx, conf.ClientConfiguration.MediaServerURL, wsHeader)
	if err != nil {
		return nil, fmt.Errorf("telemost: join: ws dial: %w", err)
	}

	sess := &telemostSession{
		ws:         wsConn,
		done:       make(chan struct{}),
		connected:  make(chan struct{}),
		pubAnswerC: make(chan string, 1),
		subAnswerC: make(chan struct{}),
		link:       c.link,
		peerID:     conf.PeerID,
	}

	if err := sess.sendHello(conf); err != nil {
		wsConn.Close() //nolint:errcheck
		return nil, fmt.Errorf("telemost: join: hello: %w", err)
	}

	// runSignaling blocks until ICE is connected (or fails). It starts
	// pingLoop and readLoop internally as background goroutines.
	if err := sess.runSignaling(ctx, conf); err != nil {
		sess.Close()
		return nil, err
	}

	return sess, nil
}

const (
	wsPingInterval = 4 * time.Second  // ping every 4 s — server drops idle connections
	wsPongWait     = 15 * time.Second // declare dead after 3 missed pings
	wsWriteWait    = 5 * time.Second
)

type telemostSession struct {
	api *webrtcLib.API

	ws        *websocket.Conn
	wsMu      sync.Mutex
	pc        *webrtcLib.PeerConnection
	done      chan struct{}
	doneOnce  sync.Once
	connected chan struct{} // closed when publisher PC reaches Connected state

	// Our own participant ID (from conferenceResponse.PeerID).
	peerID string

	// Subscriber PC — separate pion connection for receiving remote tracks.
	// Saved here so readLoop can route ICE candidates to the correct PC.
	subPC      *webrtcLib.PeerConnection
	subMu      sync.Mutex
	iceServers []webrtcLib.ICEServer

	// pubICEServers / subICEServers are derived from iceServers by splitting
	// TURN credential sets so that publisher and subscriber allocate on different
	// relays and avoid exhausting the per-session TURN allocation budget.
	pubICEServers []webrtcLib.ICEServer
	subICEServers []webrtcLib.ICEServer

	// link is stored so handleSubscriberOffer can fetch fresh TURN credentials
	// independently from the publisher's allocation.
	link string

	// Data channel (legacy; kept for backward compat but no longer required)
	dc        *webrtcLib.DataChannel
	onMessage func([]byte)
	onMsgMu   sync.Mutex

	// publisher signaling
	pubAnswerC chan string

	// subAnswerC is closed by handleSubscriberOffer once subscriberSdpAnswer
	// has been written to the wire. runSignaling waits on it before sending
	// publisherOffer so the server sees the answer before the offer.
	subAnswerC    chan struct{}
	subAnswerOnce sync.Once

	// Audio track — publisher sends our mic audio as Opus RTP to the SFU.
	audioTrack *webrtcLib.TrackLocalStaticSample
	onAudio    func([]byte)
	onAudioMu  sync.Mutex

	// Pending publisher ICE candidates received before SetRemoteDescription.
	// pubDescSet is true once the remote description is set; guarded by pendingPubMu.
	pendingPubCandidates []*WebRTCIceCandidate
	pendingPubMu         sync.Mutex
	pubDescSet           bool

	// Pending subscriber ICE candidates — buffered if they arrive before subPC
	// is assigned (tiny window between subscriberSdpOffer and SetRemoteDescription).
	// Guarded by subMu (same lock used for subPC).
	pendingSubCandidates []*WebRTCIceCandidate
}

// ── Audio track methods ───────────────────────────────────────────────────────

// SendAudio sends an encoded audio payload as an RTP frame on the audio track.
// payload is the Opus-encoded byte slice (optionally AES-256-GCM encrypted).
// To other Telemost participants without the key it sounds like noise.
func (s *telemostSession) SendAudio(data []byte) error {
	return s.audioTrack.WriteSample(media.Sample{
		Data:     data,
		Duration: 20 * time.Millisecond,
	})
}

// SetOnAudio registers a callback invoked for each incoming audio RTP payload
// received on the subscriber connection.
func (s *telemostSession) SetOnAudio(fn func([]byte)) {
	s.onAudioMu.Lock()
	s.onAudio = fn
	s.onAudioMu.Unlock()
}

// ── Data channel methods (legacy) ─────────────────────────────────────────────

func (s *telemostSession) Send(data []byte) error {
	if s.dc == nil {
		return fmt.Errorf("telemost: data channel not open")
	}
	return s.dc.Send(data)
}

func (s *telemostSession) SetOnMessage(fn func([]byte)) {
	s.onMsgMu.Lock()
	s.onMessage = fn
	s.onMsgMu.Unlock()
}

func (s *telemostSession) Done() <-chan struct{} { return s.done }

func (s *telemostSession) Close() {
	select {
	case <-s.done:
		// already closed
	default:
		close(s.done)
	}
	if s.ws != nil {
		s.ws.Close()
	}
	if s.pc != nil {
		s.pc.Close()
	}
	if s.subPC != nil {
		s.subPC.Close()
	}
	return
}

func (s *telemostSession) runSignaling(ctx context.Context, _ conferenceResponse) error {
	wsConn := s.ws

	// ── Phase 1: wait for serverHello ────────────────────────────────────────
	wsConn.SetReadDeadline(time.Now().Add(30 * time.Second))
	var serverHelloUID string
	var subscriberOfferSDP string
	var subscriberPcSeq int

	for {
		_, raw, err := wsConn.ReadMessage()
		if err != nil {
			return fmt.Errorf("telemost: waiting for serverHello: %w", err)
		}
		var m signalingMsg
		if err := json.Unmarshal(raw, &m); err != nil || m.ServerHello == nil {
			log.Printf("telemost: pre-hello msg (skipping): %.80s", raw)
			continue
		}
		serverHelloUID = m.UID
		for _, srv := range m.ServerHello.RtcConfiguration.IceServers {
			is := webrtcLib.ICEServer{Username: srv.Username, Credential: srv.Credential}
			for _, u := range srv.Urls {
				is.URLs = append(is.URLs, u)
			}
			s.iceServers = append(s.iceServers, is)
		}
		if m.ServerHello.SubscriberOffer != nil {
			subscriberOfferSDP = m.ServerHello.SubscriberOffer.SDP
			subscriberPcSeq = m.ServerHello.SubscriberOffer.PcSeq
		}
		log.Printf("telemost: serverHello ok — uid=%s iceServers=%d subOffer=%v pcSeq=%d",
			serverHelloUID, len(s.iceServers), subscriberOfferSDP != "", subscriberPcSeq)
		break
	}

	log.Printf("telemost: ICE servers count: %d", len(s.iceServers))
	for i, srv := range s.iceServers {
		log.Printf("telemost: ICE server[%d]: urls=%v, user=%s", i, srv.URLs, srv.Username)
	}

	// Subscriber uses STUN-only ICE: TURN relay requires CreatePermission for the
	// remote peer's IP, but the Telemost SFU never sends its ICE candidates to us,
	// so Pion can't create the permission and the TURN relay channel never opens.
	// STUN srflx candidates work fine (simple.go proves this) — use them for sub.
	for _, srv := range s.iceServers {
		if srv.Username == "" {
			s.subICEServers = append(s.subICEServers, srv)
		}
	}
	s.pubICEServers = s.iceServers
	// If serverHello returned only TURN servers (all have credentials), fall back to
	// the same hardcoded STUN URLs that simple.go uses — proven to work for subscriber.
	if len(s.subICEServers) == 0 {
		s.subICEServers = []webrtcLib.ICEServer{
			{URLs: []string{"stun:stun.rtc.yandex.net", "stun:turn.tel.yandex.net"}},
		}
		log.Printf("telemost: subICEServers was empty — using hardcoded STUN fallback")
	}
	log.Printf("telemost: subICEServers (STUN-only): %d, pubICEServers (all): %d",
		len(s.subICEServers), len(s.pubICEServers))

	// Ack the serverHello
	if serverHelloUID != "" {
		if err := s.writeJSON(map[string]interface{}{
			"uid": serverHelloUID,
			"ack": map[string]interface{}{
				"status": map[string]string{"code": "OK"},
			},
		}); err != nil {
			return fmt.Errorf("telemost: ack serverHello: %w", err)
		}
	}

	// ── Phase 2: WebSocket keepalive ─────────────────────────────────────────
	wsConn.SetReadDeadline(time.Now().Add(wsPongWait))
	wsConn.SetPongHandler(func(string) error {
		return wsConn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	go s.pingLoop(ctx)

	// ── Phase 3: create WebRTC PeerConnection ────────────────────────────────
	se := webrtcLib.SettingEngine{}
	se.SetInterfaceFilter(func(iface string) bool {
		return !strings.HasPrefix(iface, "docker") &&
			!strings.HasPrefix(iface, "br-") &&
			!strings.HasPrefix(iface, "veth") &&
			!strings.HasPrefix(iface, "wg")
	})

	// Register all standard codecs (audio + video).
	// VIDEO CODECS ARE REQUIRED even though we don't use video: the SFU offer
	// contains video_AA and video_AB m-lines. RFC 8829 requires our answer to
	// include every m-line from the offer. Without video codecs registered, Pion
	// silently drops the video m-lines from the answer (wrong m-line count) →
	// SFU rejects the answer → never sends subscriber ICE candidates → ICE fails.
	pubMe := &webrtcLib.MediaEngine{}
	if err := pubMe.RegisterDefaultCodecs(); err != nil {
		return fmt.Errorf("telemost: register codecs: %w", err)
	}

	api := webrtcLib.NewAPI(
		webrtcLib.WithSettingEngine(se),
		webrtcLib.WithMediaEngine(pubMe),
	)
	s.api = api

	// Create PeerConnection
	pc, err := api.NewPeerConnection(webrtcLib.Configuration{
		ICEServers: s.iceServers,
	})
	if err != nil {
		return fmt.Errorf("telemost: new PC: %w", err)
	}
	s.pc = pc

	// ── Data channel (required for Telemost) ─────────────────────────────────
	dc, err := pc.CreateDataChannel("control", &webrtcLib.DataChannelInit{
		Ordered: boolPtr(true),
	})
	if err != nil {
		log.Printf("⚠️ Failed to create data channel: %v", err)
	} else {
		log.Printf("✅ Data channel created: %s", dc.Label())
		dc.OnOpen(func() {
			log.Printf("✅ Data channel opened")
			dc.Send([]byte(`{"type":"ready"}`)) //nolint:errcheck
		})
		dc.OnMessage(func(msg webrtcLib.DataChannelMessage) {
			log.Printf("telemost: data channel message: %s", string(msg.Data))
		})
	}

	// ── Add audio send track (publisher is sendonly — no recvonly here) ──────
	// Audio receive happens via the separate subscriber PC (handleSubscriberOffer).
	// Adding a recvonly transceiver here would put a second audio m-line in our
	// publisher offer, confusing the SFU in SEPARATE offer/answer mode.
	audioTrack, err := webrtcLib.NewTrackLocalStaticSample(
		webrtcLib.RTPCodecCapability{
			MimeType:    webrtcLib.MimeTypeOpus,
			ClockRate:   48000,
			Channels:    2,
			SDPFmtpLine: "minptime=10;useinbandfec=1",
		},
		"audio", "pion",
	)
	if err != nil {
		return fmt.Errorf("telemost: audio track: %w", err)
	}
	s.audioTrack = audioTrack

	if _, err := pc.AddTransceiverFromTrack(audioTrack, webrtcLib.RTPTransceiverInit{
		Direction: webrtcLib.RTPTransceiverDirectionSendonly,
	}); err != nil {
		return fmt.Errorf("telemost: add audio transceiver: %w", err)
	}
	log.Printf("telemost: audio send transceiver added (sendonly)")

	//go func() {
	//	for {
	//		select {
	//		case <-ctx.Done():
	//			log.Printf("telemost: audio send transceiver stopped")
	//		default:
	//			audioTrack.WriteSample()
	//		}
	//	}
	//}()

	pc.OnICEConnectionStateChange(func(state webrtcLib.ICEConnectionState) {
		log.Printf("telemost: publisher ICE state: %s", state)

		switch state {
		case webrtcLib.ICEConnectionStateChecking:
			log.Printf("🔍 Publisher ICE: checking connectivity...")

		case webrtcLib.ICEConnectionStateConnected:
			log.Printf("✅ Publisher ICE: CONNECTED! Audio can be sent.")
			// Сигналим, что соединение установлено
			select {
			case <-s.connected:
			default:
				close(s.connected)
			}

		case webrtcLib.ICEConnectionStateCompleted:
			log.Printf("✅ Publisher ICE: COMPLETED (full connectivity)")

		case webrtcLib.ICEConnectionStateFailed:
			log.Printf("❌ Publisher ICE: FAILED! Check network/TURN")

		case webrtcLib.ICEConnectionStateDisconnected:
			log.Printf("⚠️ Publisher ICE: DISCONNECTED (may recover)")

		case webrtcLib.ICEConnectionStateClosed:
			log.Printf("🔒 Publisher ICE: CLOSED")
		}
	})

	// ── Create and send offer ────────────────────────────────────────────────
	// Create offer
	offer, err := pc.CreateOffer(nil)
	if err != nil {
		return fmt.Errorf("telemost: create offer: %w", err)
	}

	// SetLocalDescription (начинает ICE gathering)
	if err := pc.SetLocalDescription(offer); err != nil {
		return fmt.Errorf("telemost: set local desc: %w", err)
	} else {
		log.Printf("✅ SetLocalDescription success, ICE gathering started")
	}
	log.Printf("telemost: SetLocalDescription done")

	pc.OnICECandidate(func(c *webrtcLib.ICECandidate) {
		if c == nil {
			log.Printf("telemost: publisher ICE gathering complete")
			return
		}
		cJSON := c.ToJSON()
		log.Printf("📤 Publisher ICE candidate: %s", cJSON.Candidate[:min(80, len(cJSON.Candidate))])

		sdpMid := ""
		if cJSON.SDPMid != nil {
			sdpMid = *cJSON.SDPMid
		}
		var sdpMlineIndex uint16
		if cJSON.SDPMLineIndex != nil {
			sdpMlineIndex = *cJSON.SDPMLineIndex
		}
		ufrag := ""
		if cJSON.UsernameFragment != nil {
			ufrag = *cJSON.UsernameFragment
		}
		if err := s.writeJSON(map[string]interface{}{
			"uid": uuid.New().String(),
			"webrtcIceCandidate": map[string]interface{}{
				"candidate":        cJSON.Candidate,
				"sdpMid":           sdpMid,
				"sdpMlineIndex":    sdpMlineIndex,
				"usernameFragment": ufrag,
				"target":           "PUBLISHER",
				"pcSeq":            1,
			},
		}); err != nil {
			log.Printf("❌ Failed to send pub ICE candidate: %v", err)
		} else {
			log.Printf("✅ Publisher ICE candidate sent")
		}
	})

	// Determine the audio transceiver's mid (assigned after SetLocalDescription).
	audioMid := "0"
	for _, t := range pc.GetTransceivers() {
		if t.Kind() == webrtcLib.RTPCodecTypeAudio {
			audioMid = t.Mid()
			break
		}
	}
	log.Printf("telemost: audio transceiver mid=%s", audioMid)

	// Отправляем offer ПОСЛЕ установки OnICECandidate.
	// The browser includes a "tracks" array so the SFU knows our audio track's mid.
	// Without it, the SFU may not route audio to/from us.
	if err := s.writeJSON(map[string]interface{}{
		"uid": uuid.New().String(),
		"publisherSdpOffer": map[string]interface{}{
			"pcSeq": 1,
			"sdp":   offer.SDP,
			"type":  "offer",
			"tracks": []map[string]interface{}{
				{
					"mid":            audioMid,
					"transceiverMid": audioMid,
					"kind":           "AUDIO",
					"priority":       0,
					"label":          "Microphone",
					"codecs":         map[string]interface{}{},
					"groupId":        1,
					"description":    "",
				},
			},
		},
	}); err != nil {
		return fmt.Errorf("telemost: send publisherSdpOffer: %w", err)
	}
	log.Printf("telemost: publisherSdpOffer sent (audioMid=%s, with tracks)", audioMid)

	// Start readLoop
	go s.readLoop(ctx)

	// If the subscriber offer arrived inside serverHello (ON_HELLO mode), handle it
	// now. The SFU might NOT send a separate subscriberSdpOffer message in this mode,
	// so this is the only chance to create the subscriber PC.
	if subscriberOfferSDP != "" {
		log.Printf("telemost: subscriber offer was in serverHello — handling now (pcSeq=%d)", subscriberPcSeq)
		go s.handleSubscriberOffer(subscriberOfferSDP, subscriberPcSeq)
	}

	// Wait for publisher answer
	select {
	case answerSDP := <-s.pubAnswerC:
		log.Printf("telemost: publisherSdpAnswer received")

		// ✅ КРИТИЧЕСКИ ВАЖНО: Устанавливаем remote description
		if err := pc.SetRemoteDescription(webrtcLib.SessionDescription{
			Type: webrtcLib.SDPTypeAnswer,
			SDP:  answerSDP,
		}); err != nil {
			return fmt.Errorf("telemost: set remote desc: %w", err)
		}
		log.Printf("✅ Remote description set for publisher PC")

		// Set pubDescSet and flush any publisher ICE candidates that arrived
		// before we processed the answer (common race: server sends candidates
		// immediately after the answer, readLoop queues them).
		s.pendingPubMu.Lock()
		s.pubDescSet = true
		pendingPub := s.pendingPubCandidates
		s.pendingPubCandidates = nil
		s.pendingPubMu.Unlock()

		for _, cand := range pendingPub {
			mid := cand.SDPMid
			idx := cand.SDPMLineIndex
			if err := pc.AddICECandidate(webrtcLib.ICECandidateInit{
				Candidate:     cand.Candidate,
				SDPMid:        &mid,
				SDPMLineIndex: &idx,
			}); err != nil {
				log.Printf("❌ Flushed pub ICE failed: %v", err)
			} else {
				log.Printf("✅ Flushed queued pub ICE candidate")
			}
		}
		if len(pendingPub) > 0 {
			log.Printf("telemost: flushed %d pending pub ICE candidates", len(pendingPub))
		}

	case <-time.After(30 * time.Second):
		return fmt.Errorf("telemost: timeout waiting for publisherAnswer")
	case <-ctx.Done():
		return ctx.Err()
	}

	// Wait for ICE connection
	select {
	case <-s.connected:
		log.Printf("telemost: ICE connected — call is live")
		return nil
	case <-time.After(30 * time.Second):
		return fmt.Errorf("telemost: timeout waiting for ICE connection")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func boolPtr(b bool) *bool {
	return &b
}

func (s *telemostSession) handleSubscriberOffer(offerSDP string, pcSeq int) {
	log.Printf("telemost: handling subscriberSdpOffer (pcSeq=%d)", pcSeq)

	// Log offer mids for diagnostics.
	for _, line := range strings.Split(offerSDP, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "a=mid:") {
			log.Printf("📋 SFU offer mid: %s", t)
		}
	}

	// Create subscriber PC using STUN-only ICE servers.
	subPC, err := s.api.NewPeerConnection(webrtcLib.Configuration{
		ICEServers: s.subICEServers,
	})
	if err != nil {
		log.Printf("telemost: subscriber PC create: %v", err)
		return
	}

	subPC.OnICEConnectionStateChange(func(state webrtcLib.ICEConnectionState) {
		log.Printf("telemost: subscriber ICE state: %s", state)
		if state == webrtcLib.ICEConnectionStateConnected ||
			state == webrtcLib.ICEConnectionStateCompleted {
			log.Printf("✅✅✅ SUBSCRIBER ICE CONNECTED! You should hear others! ✅✅✅")
			// Poll GetStats every 5 s to confirm bytes are actually flowing from SFU.
			// Exit when the session closes to avoid accumulating leaked goroutines
			// across reconnections (each reconnect creates a new subscriber PC).
			go func() {
				ticker := time.NewTicker(5 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-s.done:
						return
					case <-ticker.C:
						stats := subPC.GetStats()
						for _, v := range stats {
							if t, ok := v.(webrtcLib.InboundRTPStreamStats); ok && t.Kind == "audio" {
								log.Printf("📊 sub inbound audio: pkts=%d bytes=%d lost=%d",
									t.PacketsReceived, t.BytesReceived, t.PacketsLost)
							}
						}
					}
				}
			}()
		}
	})

	// Register OnTrack BEFORE SetRemoteDescription so Pion auto-creates
	// transceivers from the offer and fires OnTrack when RTP arrives.
	subPC.OnTrack(func(track *webrtcLib.TrackRemote, receiver *webrtcLib.RTPReceiver) {
		log.Printf("🎵 Subscriber track: %s/%s ssrc=%d", track.Codec().MimeType, track.Kind(), track.SSRC())
		if strings.EqualFold(track.Codec().MimeType, webrtcLib.MimeTypeOpus) {
			log.Printf("🎤 Opus audio track received — starting decoder")
			go s.setupAudioDecoder(track)
		}
		// Drain RTCP to keep the receiver healthy even for video tracks we ignore.
		go func() {
			buf := make([]byte, 1500)
			for {
				if _, _, err := receiver.Read(buf); err != nil {
					return
				}
			}
		}()
	})

	subPC.OnConnectionStateChange(func(state webrtcLib.PeerConnectionState) {
		log.Printf("telemost: subscriber PC state: %s", state)
	})

	// The SFU's subscriber offer includes a data channel (mid:4, sendrecv).
	// The controller uses it for slot assignments and media routing commands.
	// Log all incoming messages so we can see what the SFU sends us.
	subPC.OnDataChannel(func(dc *webrtcLib.DataChannel) {
		log.Printf("telemost: subscriber data channel opened: label=%s id=%d", dc.Label(), dc.ID())
		dc.OnOpen(func() {
			log.Printf("telemost: subscriber DC ready: %s", dc.Label())
		})
		dc.OnMessage(func(msg webrtcLib.DataChannelMessage) {
			log.Printf("telemost: subscriber DC msg: %s", string(msg.Data))
		})
	})

	// Trickle ICE: send each gathered candidate immediately via WebSocket,
	// mirroring the browser's behaviour. The SFU expects trickle ICE for
	// the subscriber PC — sending a complete SDP 10 s late causes slot
	// mapping to time out before the answer is processed.
	subPC.OnICECandidate(func(c *webrtcLib.ICECandidate) {
		if c == nil {
			log.Printf("telemost: subscriber ICE gathering complete")
			return
		}
		cJSON := c.ToJSON()
		sdpMid := ""
		if cJSON.SDPMid != nil {
			sdpMid = *cJSON.SDPMid
		}
		var sdpMlineIndex uint16
		if cJSON.SDPMLineIndex != nil {
			sdpMlineIndex = *cJSON.SDPMLineIndex
		}
		ufrag := ""
		if cJSON.UsernameFragment != nil {
			ufrag = *cJSON.UsernameFragment
		}
		log.Printf("📤 sub trickle: %s", cJSON.Candidate[:min(80, len(cJSON.Candidate))])
		if err := s.writeJSON(map[string]interface{}{
			"uid": uuid.New().String(),
			"webrtcIceCandidate": map[string]interface{}{
				"candidate":        cJSON.Candidate,
				"sdpMid":           sdpMid,
				"sdpMlineIndex":    sdpMlineIndex,
				"usernameFragment": ufrag,
				"target":           "SUBSCRIBER",
				"pcSeq":            pcSeq,
			},
		}); err != nil {
			log.Printf("❌ sub trickle send: %v", err)
		}
	})

	if err := subPC.SetRemoteDescription(webrtcLib.SessionDescription{
		Type: webrtcLib.SDPTypeOffer,
		SDP:  offerSDP,
	}); err != nil {
		log.Printf("telemost: subscriber set remote desc: %v", err)
		subPC.Close()
		return
	}
	log.Printf("✅ sub: remote description set")

	// Assign subPC under subMu and flush any ICE candidates that arrived before
	// SetRemoteDescription (tiny race window between offer arriving and SRD completing).
	s.subMu.Lock()
	s.subPC = subPC
	pendingCands := s.pendingSubCandidates
	s.pendingSubCandidates = nil
	s.subMu.Unlock()

	for _, cand := range pendingCands {
		mid := cand.SDPMid
		idx := cand.SDPMLineIndex
		if err := subPC.AddICECandidate(webrtcLib.ICECandidateInit{
			Candidate:     cand.Candidate,
			SDPMid:        &mid,
			SDPMLineIndex: &idx,
		}); err != nil {
			log.Printf("❌ Flushed sub ICE failed: %v", err)
		} else {
			log.Printf("✅ Flushed queued sub ICE candidate")
		}
	}

	answer, err := subPC.CreateAnswer(nil)
	if err != nil {
		log.Printf("telemost: subscriber create answer: %v", err)
		subPC.Close()
		return
	}

	// SetLocalDescription starts ICE gathering — trickle candidates flow via OnICECandidate.
	if err := subPC.SetLocalDescription(answer); err != nil {
		log.Printf("telemost: subscriber set local desc: %v", err)
		subPC.Close()
		return
	}

	// Log answer mids to confirm Pion preserved the SFU's non-numeric mids.
	for _, line := range strings.Split(answer.SDP, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "a=mid:") {
			log.Printf("📋 our answer mid: %s", strings.TrimSpace(line))
		}
	}

	// Send answer IMMEDIATELY (no ICE gathering wait) — exactly like the browser.
	// The SFU needs the answer quickly to set up slot mappings; our trickle
	// candidates sent via OnICECandidate will arrive a few ms later.
	if err := s.writeJSON(map[string]interface{}{
		"uid": uuid.New().String(),
		"subscriberSdpAnswer": map[string]interface{}{
			"pcSeq": pcSeq,
			"sdp":   answer.SDP,
			"type":  "answer",
		},
	}); err != nil {
		log.Printf("telemost: send subscriberSdpAnswer: %v", err)
	} else {
		log.Printf("✅ subscriberSdpAnswer sent immediately (pcSeq=%d, trickle ICE)", pcSeq)
	}
}

// pingLoop sends WebSocket pings on a fixed interval to keep the connection
// alive. The server must receive a ping within wsPongWait; if it doesn't
// respond the read deadline will expire and readLoop will exit.
func (s *telemostSession) pingLoop(ctx context.Context) {
	ticker := time.NewTicker(wsPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.wsMu.Lock()
			s.ws.SetWriteDeadline(time.Now().Add(wsWriteWait)) //nolint:errcheck
			err := s.ws.WriteMessage(websocket.PingMessage, nil)
			s.ws.SetWriteDeadline(time.Time{}) //nolint:errcheck
			s.wsMu.Unlock()
			if err != nil {
				log.Printf("telemost: ping failed: %v — closing", err)
				s.Close()
				return
			}
			log.Printf("telemost: ping sent")
		case <-s.done:
			return
		case <-ctx.Done():
			return
		}
	}
}

// handleSubscriberOffer processes the SFU's subscriberSdpOffer, creates a
// real subscriber PeerConnection with OnTrack, and sends back a proper answer.
// Called from readLoop as a goroutine.

// setupAudioDecoder reads RTP packets from a remote track and routes each
// Opus payload through the onAudio callback (registered by call.go).
// call.go owns the speaker and decoder, so we don't create a second audio context here.
func (s *telemostSession) setupAudioDecoder(track *webrtcLib.TrackRemote) {
	log.Printf("🎵 setupAudioDecoder started for track: %s ssrc=%d pt=%d",
		track.Codec().MimeType, track.SSRC(), track.PayloadType())

	var pktCount int
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			log.Printf("RTP read error after %d pkts: %v", pktCount, err)
			return
		}
		pktCount++
		if pktCount <= 5 || pktCount%200 == 0 {
			log.Printf("🔊 RTP pkt #%d len=%d ssrc=%d pt=%d",
				pktCount, len(pkt.Payload), pkt.SSRC, pkt.PayloadType)
		}

		s.onAudioMu.Lock()
		fn := s.onAudio
		s.onAudioMu.Unlock()

		if fn == nil {
			if pktCount == 1 {
				log.Printf("⚠️ setupAudioDecoder: onAudio callback is nil — audio will be discarded!")
			}
			continue
		}
		fn(pkt.Payload)
	}
}

func (s *telemostSession) readLoop(ctx context.Context) {
	defer s.Close()
	for {
		_, raw, err := s.ws.ReadMessage()
		if err != nil {
			select {
			case <-s.done:
				return
			case <-ctx.Done():
				return
			default:
			}
			log.Printf("telemost: ws read error: %v", err)
			return
		}

		var m signalingMsg
		if err := json.Unmarshal(raw, &m); err != nil {
			log.Printf("telemost: unmarshal error: %v", err)
			continue
		}

		// Log keys of every message so we can see message types we're not handling.
		{
			var keys map[string]json.RawMessage
			if json.Unmarshal(raw, &keys) == nil {
				ks := make([]string, 0, len(keys))
				for k := range keys {
					if k != "uid" {
						ks = append(ks, k)
					}
				}
				log.Printf("📨 msg keys=%v uid=%s", ks, m.UID)
			}
		}

		// Обработка publisherSdpAnswer
		if m.PublisherSdpAnswer != nil {
			log.Printf("telemost: publisherSdpAnswer detected")
			select {
			case s.pubAnswerC <- m.PublisherSdpAnswer.SDP:
			default:
				log.Printf("telemost: pubAnswerC full — dropping duplicate answer")
			}
		}

		// ✅ Обработка subscriberSdpOffer
		if m.SubscriberSdpOffer != nil {
			log.Printf("telemost: subscriberSdpOffer received (pcSeq=%d) — creating subscriber PC", m.SubscriberSdpOffer.PcSeq)
			// Ack the offer message — SFU may wait for ack before sending its ICE candidates.
			if m.UID != "" {
				if err := s.writeJSON(map[string]interface{}{
					"uid": m.UID,
					"ack": map[string]interface{}{
						"status": map[string]string{"code": "OK"},
					},
				}); err != nil {
					log.Printf("telemost: ack subscriberSdpOffer: %v", err)
				} else {
					log.Printf("telemost: ack'd subscriberSdpOffer uid=%s", m.UID)
				}
			}
			go s.handleSubscriberOffer(m.SubscriberSdpOffer.SDP, m.SubscriberSdpOffer.PcSeq)
		}

		if m.WebRTCIceCandidate != nil {
			log.Printf("🔹 ICE candidate from server: target=%s", m.WebRTCIceCandidate.Target)

			if m.WebRTCIceCandidate.Target == "PUBLISHER" {
				sdpMid := m.WebRTCIceCandidate.SDPMid
				sdpIdx := m.WebRTCIceCandidate.SDPMLineIndex
				init := webrtcLib.ICECandidateInit{
					Candidate:     m.WebRTCIceCandidate.Candidate,
					SDPMid:        &sdpMid,
					SDPMLineIndex: &sdpIdx,
				}
				s.pendingPubMu.Lock()
				if s.pubDescSet && s.pc != nil {
					s.pendingPubMu.Unlock()
					if err := s.pc.AddICECandidate(init); err != nil {
						log.Printf("❌ Publisher add ICE failed: %v", err)
					} else {
						log.Printf("✅ Publisher ICE candidate added")
					}
				} else {
					log.Printf("⏳ Pub ICE candidate queued (descSet=%v)", s.pubDescSet)
					s.pendingPubCandidates = append(s.pendingPubCandidates, m.WebRTCIceCandidate)
					s.pendingPubMu.Unlock()
				}
			} else if m.WebRTCIceCandidate.Target == "SUBSCRIBER" {
				sdpMid := m.WebRTCIceCandidate.SDPMid
				sdpIdx := m.WebRTCIceCandidate.SDPMLineIndex
				init := webrtcLib.ICECandidateInit{
					Candidate:     m.WebRTCIceCandidate.Candidate,
					SDPMid:        &sdpMid,
					SDPMLineIndex: &sdpIdx,
				}
				s.subMu.Lock()
				if s.subPC != nil {
					if err := s.subPC.AddICECandidate(init); err != nil {
						log.Printf("❌ Subscriber add ICE failed: %v", err)
					} else {
						log.Printf("✅ Subscriber ICE candidate added")
					}
				} else {
					log.Printf("⏳ Sub ICE candidate queued (subPC not ready yet)")
					s.pendingSubCandidates = append(s.pendingSubCandidates, m.WebRTCIceCandidate)
				}
				s.subMu.Unlock()
			}
		}

		// Обработка acks
		if m.Ack != nil {
			log.Printf("telemost: server ack: code=%s", m.Ack.Status.Code)
		}

		if m.UpdateDescription != nil {
			log.Printf("telemost: updateDescription received (%d participants)", len(m.UpdateDescription.Description))
			for _, d := range m.UpdateDescription.Description {
				log.Printf("telemost: participant in room: id=%s name=%s sendAudio=%v",
					d.ID, d.Meta.Name, d.SendAudio)
				if d.SendAudio && d.ID != s.peerID {
					s.subscribeParticipant(d.ID, d.Meta.Name)
				}
			}
		}
		if m.UpsertDescription != nil {
			for _, d := range m.UpsertDescription.Description {
				log.Printf("telemost: participant upserted: id=%s name=%s sendAudio=%v",
					d.ID, d.Meta.Name, d.SendAudio)
				if d.SendAudio && d.ID != s.peerID {
					s.subscribeParticipant(d.ID, d.Meta.Name)
				}
			}
		}
		if m.RemoveDescription != nil {
			log.Printf("telemost: removeDescription received")
		}
		if m.VadActivity != nil {
			log.Printf("telemost: vadActivity received")
		}
		if m.ServerHello != nil {
			log.Printf("telemost: serverHello received")
		}
	}
}

// subscribeParticipant asks the SFU to route audio from the given participant
// to our subscriber slot. The exact wire format was determined by comparing
// browser WS traffic. Only call when sendAudio=true; skip self (peerID).
func (s *telemostSession) subscribeParticipant(participantID, name string) {
	msg := map[string]interface{}{
		"uid": uuid.New().String(),
		// No "media" field — browser sends subscribe without it.
		// The SFU infers audio subscription from the subscriber PC's SDP.
		"subscribe": map[string]interface{}{
			"participantId": participantID,
		},
	}
	b, _ := json.Marshal(msg)
	log.Printf("📡 subscribe → %s (%s): %s", name, participantID, b)
	if err := s.writeJSON(msg); err != nil {
		log.Printf("telemost: subscribe to %s: %v", participantID, err)
	}
}

func (s *telemostSession) writeJSON(v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	return s.ws.WriteMessage(websocket.TextMessage, b)
}

// ── Shared types ──────────────────────────────────────────────────────────────

func (s *telemostSession) sendHello(conf conferenceResponse) error {
	// sendAudio: true — we publish a real Opus audio track carrying
	// AES-256-GCM encrypted frames. Telemost sees us as a speaking participant.
	return s.writeJSON(buildHello(conf, true))
}

func fetchConference(ctx context.Context, link string) (conferenceResponse, error) {
	confPath := "/telemost_front/v2/telemost/conferences/https%3A%2F%2Ftelemost.yandex.ru%2Fj%2F" +
		link + "/connection?next_gen_media_platform_allowed=false"

	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+telemostAPIHost+confPath, nil)
	if err != nil {
		return conferenceResponse{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://telemost.yandex.ru/")
	req.Header.Set("Origin", "https://telemost.yandex.ru")
	req.Header.Set("Client-Instance-Id", uuid.New().String())

	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return conferenceResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return conferenceResponse{}, fmt.Errorf("status=%s body=%s", resp.Status, body)
	}
	var conf conferenceResponse
	if err := json.NewDecoder(resp.Body).Decode(&conf); err != nil {
		return conferenceResponse{}, err
	}
	return conf, nil
}
