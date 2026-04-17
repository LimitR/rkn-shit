package telemost

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
)

type WebRTCIceCandidate struct {
	PcSeq            int    `json:"pcSeq"`
	Target           string `json:"target"`
	Candidate        string `json:"candidate"`
	SDPMid           string `json:"sdpMid"`
	SDPMLineIndex    uint16 `json:"sdpMlineIndex"`
	UsernameFragment string `json:"usernameFragment,omitempty"` // ← добавьте
}

type ServerHello struct {
	RtcConfiguration struct {
		IceServers []struct {
			Urls       flexURLs `json:"urls"`
			Username   string   `json:"username,omitempty"`
			Credential string   `json:"credential,omitempty"`
		} `json:"iceServers"`
	} `json:"rtcConfiguration"`
	SubscriberOffer *struct {
		PcSeq int    `json:"pcSeq"` // ← добавьте это поле
		SDP   string `json:"sdp"`
	} `json:"subscriberOffer,omitempty"`
	PublisherOffer     *sdpPayload `json:"publisherOffer,omitempty"`
	CapabilitiesAnswer interface{} `json:"capabilitiesAnswer,omitempty"`
}

type signalingMsg struct {
	UID string `json:"uid"`

	Ack *struct {
		Status struct {
			Code        string `json:"code"`
			Description string `json:"description"`
		} `json:"status"`
	} `json:"ack,omitempty"`

	ServerHello *ServerHello `json:"serverHello,omitempty"`

	// publisherSdpAnswer — server's answer to our publisherSdpOffer.
	PublisherSdpAnswer *struct {
		PcSeq int    `json:"pcSeq"`
		SDP   string `json:"sdp"`
		Type  string `json:"type"`
	} `json:"publisherSdpAnswer,omitempty"`

	// publisherSdpOffer — client's offer to server (with pcSeq)
	PublisherSdpOffer *struct {
		PcSeq int    `json:"pcSeq"`
		SDP   string `json:"sdp"`
		Type  string `json:"type"`
	} `json:"publisherSdpOffer,omitempty"`

	SubscriberAnswer *sdpPayload `json:"subscriberAnswer,omitempty"`

	// subscriberSdpOffer — server's offer to client
	SubscriberSdpOffer *struct {
		PcSeq int    `json:"pcSeq"`
		SDP   string `json:"sdp"`
	} `json:"subscriberSdpOffer,omitempty"`

	// subscriberSdpAnswer — client's answer to server
	SubscriberSdpAnswer *struct {
		PcSeq int    `json:"pcSeq"`
		SDP   string `json:"sdp"`
		Type  string `json:"type"`
	} `json:"subscriberSdpAnswer,omitempty"`

	// WebRTCIceCandidate — unified ICE candidate format used by Telemost
	WebRTCIceCandidate *WebRTCIceCandidate `json:"webrtcIceCandidate,omitempty"`

	// Deprecated: kept for backward compatibility
	Candidate *struct {
		Candidate     string `json:"candidate"`
		SDPMid        string `json:"sdpMid"`
		SDPMLineIndex uint16 `json:"sdpMLineIndex"`
	} `json:"candidate,omitempty"`

	// Deprecated: kept for backward compatibility
	SubscriberCandidate *struct {
		Candidate     string `json:"candidate"`
		SDPMid        string `json:"sdpMid"`
		SDPMLineIndex uint16 `json:"sdpMLineIndex"`
	} `json:"subscriberCandidate,omitempty"`

	// Other message types
	UpdateDescription *struct {
		Description []struct {
			ID   string `json:"id"`
			Meta struct {
				Name        string `json:"name"`
				Role        string `json:"role"`
				Description string `json:"description"`
				SendAudio   bool   `json:"sendAudio"`
				SendVideo   bool   `json:"sendVideo"`
			} `json:"meta"`
			ParticipantAttributes    map[string]interface{} `json:"participantAttributes"`
			SendAudio                bool                   `json:"sendAudio"`
			SendVideo                bool                   `json:"sendVideo"`
			SendSharing              bool                   `json:"sendSharing"`
			HideFromParticipantsList bool                   `json:"hideFromParticipantsList"`
			DisconnectedAt           int64                  `json:"disconnectedAt,omitempty"`
			NetworkScore             string                 `json:"networkScore,omitempty"`
		} `json:"description"`
	} `json:"updateDescription,omitempty"`

	// upsertDescription — server sends this when a participant joins or updates.
	UpsertDescription *struct {
		Description []struct {
			ID   string `json:"id"`
			Meta struct {
				Name      string `json:"name"`
				Role      string `json:"role"`
				SendAudio bool   `json:"sendAudio"`
				SendVideo bool   `json:"sendVideo"`
			} `json:"meta"`
			SendAudio bool `json:"sendAudio"`
			SendVideo bool `json:"sendVideo"`
		} `json:"description"`
	} `json:"upsertDescription,omitempty"`

	RemoveDescription *struct {
		DescriptionId []string `json:"descriptionId"`
	} `json:"removeDescription,omitempty"`

	VadActivity *struct {
		Active bool `json:"active"`
	} `json:"vadActivity,omitempty"`
}

// sdpPayload is a helper for SDP messages
type sdpPayload struct {
	SDP   string `json:"sdp"`
	Type  string `json:"type"`
	PcSeq int    `json:"pcSeq"`
}

func (f *flexURLs) UnmarshalJSON(data []byte) error {
	var single string
	if err := json.Unmarshal(data, &single); err == nil {
		*f = []string{single}
		return nil
	}
	var multi []string
	if err := json.Unmarshal(data, &multi); err == nil {
		*f = multi
		return nil
	}
	return fmt.Errorf("flexURLs: cannot unmarshal %s", string(data))
}

type partMeta struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Description string `json:"description"`
	SendAudio   bool   `json:"sendAudio"`
	SendVideo   bool   `json:"sendVideo"`
}

type partAttrs struct {
	Name        string `json:"name"`
	Role        string `json:"role"`
	Description string `json:"description"`
}

type sdkInfo struct {
	Implementation string `json:"implementation"`
	Version        string `json:"version"`
	UserAgent      string `json:"userAgent"`
	HwConcurrency  int    `json:"hwConcurrency"`
}

type capabilities struct {
	OfferAnswerMode             []string `json:"offerAnswerMode"`
	InitialSubscriberOffer      []string `json:"initialSubscriberOffer"`
	SlotsMode                   []string `json:"slotsMode"`
	SimulcastMode               []string `json:"simulcastMode"`
	SelfVadStatus               []string `json:"selfVadStatus"`
	DataChannelSharing          []string `json:"dataChannelSharing"`
	VideoEncoderConfig          []string `json:"videoEncoderConfig"`
	DataChannelVideoCodec       []string `json:"dataChannelVideoCodec"`
	BandwidthLimitationReason   []string `json:"bandwidthLimitationReason"`
	SdkDefaultDeviceManagement  []string `json:"sdkDefaultDeviceManagement"`
	JoinOrderLayout             []string `json:"joinOrderLayout"`
	PinLayout                   []string `json:"pinLayout"`
	SendSelfViewVideoSlot       []string `json:"sendSelfViewVideoSlot"`
	ServerLayoutTransition      []string `json:"serverLayoutTransition"`
	SdkPublisherOptimizeBitrate []string `json:"sdkPublisherOptimizeBitrate"`
	SdkNetworkLostDetection     []string `json:"sdkNetworkLostDetection"`
	SdkNetworkPathMonitor       []string `json:"sdkNetworkPathMonitor"`
	PublisherVp9                []string `json:"publisherVp9"`
	SvcMode                     []string `json:"svcMode"`
	SubscriberOfferAsyncAck     []string `json:"subscriberOfferAsyncAck"`
	SvcModes                    []string `json:"svcModes"`
	ReportTelemetryModes        []string `json:"reportTelemetryModes"`
	KeepDefaultDevicesModes     []string `json:"keepDefaultDevicesModes"`
}

type helloPayload struct {
	ParticipantMeta        partMeta     `json:"participantMeta"`
	ParticipantAttributes  partAttrs    `json:"participantAttributes"`
	SendAudio              bool         `json:"sendAudio"`
	SendVideo              bool         `json:"sendVideo"`
	SendSharing            bool         `json:"sendSharing"`
	ParticipantID          string       `json:"participantId"`
	RoomID                 string       `json:"roomId"`
	ServiceName            string       `json:"serviceName"`
	Credentials            string       `json:"credentials"`
	CapabilitiesOffer      capabilities `json:"capabilitiesOffer"`
	SdkInfo                sdkInfo      `json:"sdkInfo"`
	SdkInitializationID    string       `json:"sdkInitializationId"`
	DisablePublisher       bool         `json:"disablePublisher"`
	DisableSubscriber      bool         `json:"disableSubscriber"`
	DisableSubscriberAudio bool         `json:"disableSubscriberAudio"`
}

type helloRequest struct {
	UID   string       `json:"uid"`
	Hello helloPayload `json:"hello"`
}

func buildHello(conf conferenceResponse, sendAudio bool) helloRequest {
	caps := capabilities{
		OfferAnswerMode:             []string{"SEPARATE"},
		InitialSubscriberOffer:      []string{"ON_HELLO"},
		SlotsMode:                   []string{"FROM_CONTROLLER"},
		SimulcastMode:               []string{"DISABLED"},
		SelfVadStatus:               []string{"FROM_SERVER"},
		DataChannelSharing:          []string{"TO_RTP"},
		VideoEncoderConfig:          []string{"NO_CONFIG"},
		DataChannelVideoCodec:       []string{"VP8"},
		BandwidthLimitationReason:   []string{"BANDWIDTH_REASON_DISABLED"},
		SdkDefaultDeviceManagement:  []string{"SDK_DEFAULT_DEVICE_MANAGEMENT_DISABLED"},
		JoinOrderLayout:             []string{"JOIN_ORDER_LAYOUT_DISABLED"},
		PinLayout:                   []string{"PIN_LAYOUT_DISABLED"},
		SendSelfViewVideoSlot:       []string{"SEND_SELF_VIEW_VIDEO_SLOT_DISABLED"},
		ServerLayoutTransition:      []string{"SERVER_LAYOUT_TRANSITION_DISABLED"},
		SdkPublisherOptimizeBitrate: []string{"SDK_PUBLISHER_OPTIMIZE_BITRATE_DISABLED"},
		SdkNetworkLostDetection:     []string{"SDK_NETWORK_LOST_DETECTION_DISABLED"},
		SdkNetworkPathMonitor:       []string{"SDK_NETWORK_PATH_MONITOR_DISABLED"},
		PublisherVp9:                []string{"PUBLISH_VP9_DISABLED"},
		SvcMode:                     []string{"SVC_MODE_DISABLED"},
		SubscriberOfferAsyncAck:     []string{"SUBSCRIBER_OFFER_ASYNC_ACK_DISABLED"},
		SvcModes:                    []string{"FALSE"},
		ReportTelemetryModes:        []string{"TRUE"},
		KeepDefaultDevicesModes:     []string{"TRUE"},
	}
	return helloRequest{
		UID: uuid.New().String(),
		Hello: helloPayload{
			ParticipantMeta:        partMeta{Name: "Гость", Role: "SPEAKER", SendAudio: sendAudio},
			ParticipantAttributes:  partAttrs{Name: "Гость", Role: "SPEAKER"},
			SendAudio:              sendAudio,
			ParticipantID:          conf.PeerID,
			RoomID:                 conf.RoomID,
			ServiceName:            "telemost",
			Credentials:            conf.Credentials,
			DisablePublisher:       false,
			DisableSubscriber:      false,
			DisableSubscriberAudio: false, // must be explicit; omission → SFU may default to true
			SdkInfo: sdkInfo{
				Implementation: "browser",
				Version:        "5.27.0",
				UserAgent:      userAgent,
				HwConcurrency:  4,
			},
			SdkInitializationID: uuid.New().String(),
			CapabilitiesOffer:   caps,
		},
	}
}

func GetPtr[T any](t T) *T {
	return &t
}
