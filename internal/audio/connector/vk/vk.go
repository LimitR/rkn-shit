// Package vk provides a TURNConnector that extracts TURN credentials from
// a VK conference call invite link and allocates a relay.
package vk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/bschaatsbergen/dnsdialer"
	"github.com/google/uuid"

	"rknshit-phone/internal/audio/connector"
)

const (
	clientID     = "6287487"
	clientSecret = "QbYic1K3lEV5kTGiqlq2"
	appKey       = "CGMMEJLGDIHBABABA"
)

// Connector implements connector.TURNConnector using a VK conference link.
type Connector struct {
	link string
}

// New creates a VK Connector from a full VK call URL or just the token part.
func New(link string) *Connector {
	if idx := strings.Index(link, "join/"); idx != -1 {
		link = link[idx+5:]
	}
	if idx := strings.IndexAny(link, "/?#"); idx != -1 {
		link = link[:idx]
	}
	return &Connector{link: link}
}

// Dial implements connector.TURNConnector.
func (c *Connector) Dial(ctx context.Context) (net.PacketConn, string, error) {
	dialer := dnsdialer.New(
		dnsdialer.WithResolvers("77.88.8.8:53", "77.88.8.1:53", "8.8.8.8:53", "8.8.4.4:53", "1.1.1.1:53"),
		dnsdialer.WithStrategy(dnsdialer.Fallback{}),
		dnsdialer.WithCache(100, 10*time.Hour, 10*time.Hour),
	)
	user, pass, addr, err := getCreds(c.link, dialer)
	if err != nil {
		return nil, "", fmt.Errorf("vk: get creds: %w", err)
	}
	return connector.DialTURN(ctx, addr, user, pass)
}

func getCreds(link string, dialer *dnsdialer.Dialer) (user, pass, addr string, retErr error) {
	doReq := func(data, url string) (map[string]interface{}, error) {
		client := &http.Client{
			Timeout: 20 * time.Second,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 100,
				IdleConnTimeout:     90 * time.Second,
				DialContext:         dialer.DialContext,
			},
		}
		defer client.CloseIdleConnections()

		req, err := http.NewRequest("POST", url, bytes.NewBufferString(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		resp, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() {
			if e := resp.Body.Close(); e != nil {
				log.Printf("vk: close body: %v", e)
			}
		}()

		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, err
		}
		var out map[string]interface{}
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, err
		}
		return out, nil
	}

	defer func() {
		if r := recover(); r != nil {
			retErr = fmt.Errorf("vk: creds panic: %v", r)
		}
	}()

	resp, err := doReq(
		"client_id="+clientID+"&token_type=messages&client_secret="+clientSecret+"&version=1&app_id="+clientID,
		"https://login.vk.ru/?act=get_anonym_token",
	)
	if err != nil {
		return "", "", "", err
	}
	token1 := resp["data"].(map[string]interface{})["access_token"].(string)

	resp, err = doReq(
		"vk_join_link=https://vk.com/call/join/"+link+"&name=123&access_token="+token1,
		"https://api.vk.ru/method/calls.getAnonymousToken?v=5.274&client_id="+clientID,
	)
	if err != nil {
		return "", "", "", err
	}
	token2 := resp["response"].(map[string]interface{})["token"].(string)

	deviceID := uuid.New().String()
	resp, err = doReq(
		"session_data=%7B%22version%22%3A2%2C%22device_id%22%3A%22"+deviceID+
			"%22%2C%22client_version%22%3A1.1%2C%22client_type%22%3A%22SDK_JS%22%7D"+
			"&method=auth.anonymLogin&format=JSON&application_key="+appKey,
		"https://calls.okcdn.ru/fb.do",
	)
	if err != nil {
		return "", "", "", err
	}
	token3 := resp["session_key"].(string)

	resp, err = doReq(
		"joinLink="+link+"&isVideo=false&protocolVersion=5&anonymToken="+token2+
			"&method=vchat.joinConversationByLink&format=JSON&application_key="+appKey+
			"&session_key="+token3,
		"https://calls.okcdn.ru/fb.do",
	)
	if err != nil {
		return "", "", "", err
	}

	turnSrv := resp["turn_server"].(map[string]interface{})
	user = turnSrv["username"].(string)
	pass = turnSrv["credential"].(string)
	rawURL := turnSrv["urls"].([]interface{})[0].(string)
	clean := strings.Split(rawURL, "?")[0]
	addr = strings.TrimPrefix(strings.TrimPrefix(clean, "turn:"), "turns:")
	return user, pass, addr, nil
}
