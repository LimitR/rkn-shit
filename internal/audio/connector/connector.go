// Package connector defines the TURNConnector interface and provides
// a shared helper for dialling a TURN server over TCP.
package connector

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/pion/logging"
	"github.com/pion/turn/v5"
)

// TURNConnector abstracts TURN credential-fetching and relay allocation.
type TURNConnector interface {
	Dial(ctx context.Context) (relayConn net.PacketConn, relayAddr string, err error)
}

// WebRTCSession is a bidirectional covert channel over a Telemost WebRTC connection.
// Audio track: encrypted audio frames (nonce+ct+tag) sent/received as RTP payloads.
// Data channel: kept for legacy compatibility.
type WebRTCSession interface {
	// Audio track — primary covert channel.
	// payload is the encoded (Opus) byte slice, optionally AES-256-GCM encrypted.
	// Other participants without the key hear noise; their audio is silently skipped.
	SendAudio(payload []byte) error
	SetOnAudio(fn func(payload []byte))

	// Data channel — legacy / fallback.
	Send(data []byte) error
	SetOnMessage(fn func([]byte))

	Done() <-chan struct{}
	Close()
}

// WebRTCConnector can join a conference call and return a WebRTCSession.
type WebRTCConnector interface {
	Join(ctx context.Context) (WebRTCSession, error)
}

// DialTURN connects to addr via TCP, creates a TURN client, allocates a relay,
// and returns the relay PacketConn.
func DialTURN(ctx context.Context, addr, user, pass string) (net.PacketConn, string, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var d net.Dialer
	tcpConn, err := d.DialContext(dialCtx, "tcp", addr)
	if err != nil {
		return nil, "", fmt.Errorf("connector: dial TURN %s: %w", addr, err)
	}

	lf := logging.NewDefaultLoggerFactory()
	lf.DefaultLogLevel = logging.LogLevelWarn

	client, err := turn.NewClient(&turn.ClientConfig{
		STUNServerAddr: addr,
		TURNServerAddr: addr,
		Conn:           turn.NewSTUNConn(tcpConn),
		Username:       user,
		Password:       pass,
		LoggerFactory:  lf,
	})
	if err != nil {
		tcpConn.Close() //nolint:errcheck
		return nil, "", fmt.Errorf("connector: TURN client: %w", err)
	}

	if err := client.Listen(); err != nil {
		client.Close()
		tcpConn.Close() //nolint:errcheck
		return nil, "", fmt.Errorf("connector: TURN listen: %w", err)
	}

	tcpConn.SetDeadline(time.Now().Add(15 * time.Second)) //nolint:errcheck
	relayConn, err := client.Allocate()
	tcpConn.SetDeadline(time.Time{}) //nolint:errcheck
	if err != nil {
		client.Close()
		tcpConn.Close() //nolint:errcheck
		return nil, "", fmt.Errorf("connector: TURN allocate: %w", err)
	}

	relayAddr := relayConn.LocalAddr().String()

	go func() {
		<-ctx.Done()
		relayConn.Close() //nolint:errcheck
		client.Close()
		tcpConn.Close() //nolint:errcheck
	}()

	return relayConn, relayAddr, nil
}
