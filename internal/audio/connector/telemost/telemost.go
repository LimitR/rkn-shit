// Package telemost provides a TURNConnector that extracts TURN credentials
// from a Yandex Telemost conference link and allocates a relay.
package telemost

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"rknshit-phone/internal/audio/connector"
)

const (
	telemostAPIHost = "cloud-api.yandex.ru"
	userAgent       = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36"
)

// Connector implements connector.TURNConnector and connector.WebRTCConnector.
type Connector struct {
	link string
}

// New creates a Telemost Connector from a full Telemost URL or bare token.
func New(link string) *Connector {
	if idx := strings.Index(link, "j/"); idx != -1 {
		link = link[idx+2:]
	}
	if idx := strings.IndexAny(link, "/?#"); idx != -1 {
		link = link[:idx]
	}
	return &Connector{link: link}
}

// Dial implements connector.TURNConnector.
func (c *Connector) Dial(ctx context.Context) (net.PacketConn, string, error) {
	user, pass, addr, err := getCreds(c.link)
	if err != nil {
		return nil, "", fmt.Errorf("telemost: get creds: %w", err)
	}
	return connector.DialTURN(ctx, addr, user, pass)
}

type conferenceResponse struct {
	URI                 string `json:"uri"`
	RoomID              string `json:"room_id"`
	PeerID              string `json:"peer_id"`
	ClientConfiguration struct {
		MediaServerURL string `json:"media_server_url"`
	} `json:"client_configuration"`
	Credentials string `json:"credentials"`
}

type flexURLs []string

type wssResponse struct {
	UID         string `json:"uid"`
	ServerHello struct {
		RtcConfiguration struct {
			IceServers []struct {
				Urls       flexURLs `json:"urls"`
				Username   string   `json:"username,omitempty"`
				Credential string   `json:"credential,omitempty"`
			} `json:"iceServers"`
		} `json:"rtcConfiguration"`
	} `json:"serverHello"`
}

type wssAck struct {
	Uid string `json:"uid"`
	Ack struct {
		Status struct {
			Code string `json:"code"`
		} `json:"status"`
	} `json:"ack"`
}

func getCreds(link string) (user, pass, addr string, err error) {
	confPath := "/telemost_front/v2/telemost/conferences/https%3A%2F%2Ftelemost.yandex.ru%2Fj%2F" +
		link + "/connection?next_gen_media_platform_allowed=false"

	httpClient := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 100,
			IdleConnTimeout:     90 * time.Second,
		},
	}
	defer httpClient.CloseIdleConnections()

	req, err := http.NewRequest("GET", "https://"+telemostAPIHost+confPath, nil)
	if err != nil {
		return "", "", "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Referer", "https://telemost.yandex.ru/")
	req.Header.Set("Origin", "https://telemost.yandex.ru")
	req.Header.Set("Client-Instance-Id", uuid.New().String())

	resp, err := httpClient.Do(req)
	if err != nil {
		return "", "", "", err
	}
	defer func() {
		if e := resp.Body.Close(); e != nil {
			log.Printf("telemost: close body: %v", e)
		}
	}()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", "", "", fmt.Errorf("telemost: conference API: status=%s body=%s", resp.Status, body)
	}

	var conf conferenceResponse
	if err := json.NewDecoder(resp.Body).Decode(&conf); err != nil {
		return "", "", "", fmt.Errorf("telemost: decode conference: %w", err)
	}

	wsHeader := http.Header{}
	wsHeader.Set("Origin", "https://telemost.yandex.ru")
	wsHeader.Set("User-Agent", userAgent)

	wsCtx, wsCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer wsCancel()

	wsDialer := websocket.Dialer{}
	wsConn, _, err := wsDialer.DialContext(wsCtx, conf.ClientConfiguration.MediaServerURL, wsHeader)
	if err != nil {
		return "", "", "", fmt.Errorf("telemost: websocket dial: %w", err)
	}
	defer func() {
		if e := wsConn.Close(); e != nil {
			log.Printf("telemost: close ws: %v", e)
		}
	}()

	hello := buildHello(conf, false)
	if err := wsConn.WriteJSON(hello); err != nil {
		return "", "", "", fmt.Errorf("telemost: ws write hello: %w", err)
	}
	wsConn.SetReadDeadline(time.Now().Add(15 * time.Second)) //nolint:errcheck

	for {
		_, msg, err := wsConn.ReadMessage()
		if err != nil {
			log.Printf("telemost: ws read: %v", err)
			return "", "", "", fmt.Errorf("telemost: ws read: %w", err)
		}

		var ack wssAck
		if err := json.Unmarshal(msg, &ack); err == nil && ack.Ack.Status.Code != "" {
			continue
		}

		var wsr wssResponse
		if err := json.Unmarshal(msg, &wsr); err == nil {
			for _, srv := range wsr.ServerHello.RtcConfiguration.IceServers {
				for _, u := range srv.Urls {
					if !strings.HasPrefix(u, "turn:") && !strings.HasPrefix(u, "turns:") {
						continue
					}
					if strings.Contains(u, "transport=tcp") {
						continue
					}
					clean := strings.Split(u, "?")[0]
					addr = strings.TrimPrefix(strings.TrimPrefix(clean, "turn:"), "turns:")
					return srv.Username, srv.Credential, addr, nil
				}
			}
		}
	}
}
