//go:build ios

package audio

import (
	"encoding/binary"
	"fmt"
	"io"
	"time"

	"github.com/ebitengine/oto/v3"
)

// ── Microphone ────────────────────────────────────────────────────────────────
//
// Real mic capture on Android/iOS requires platform-specific code (OpenSL ES /
// AAudio on Android, AVAudioEngine on iOS) — not yet implemented.
// The stub returns silence so the app compiles and runs; the receiver side
// (speaker playback) works fully.

type mobileMic struct{}

// OpenMicrophone returns a silent mic stub on mobile.
func OpenMicrophone() (MicReader, error) {
	return &mobileMic{}, nil
}

func (m *mobileMic) ReadFrame() ([]int16, error) {
	// Sleep for one frame duration so the send loop runs at the correct rate.
	time.Sleep(FrameMs * time.Millisecond)
	return make([]int16, FrameSamples), nil
}

func (m *mobileMic) Close() {}

// ── Speaker ───────────────────────────────────────────────────────────────────
//
// Uses github.com/hajimehoshi/oto/v2 which works on Android (OpenSL ES / AAudio)
// and iOS (AudioToolbox) without any JNI/NDK code from our side.

type mobileSpeaker struct {
	pw     *io.PipeWriter
	player *oto.Player
}

// OpenSpeaker opens the device speaker via oto.
func OpenSpeaker() (SpeakerWriter, error) {
	op := &oto.NewContextOptions{
		SampleRate:   SampleRate,
		ChannelCount: Channels,
		Format:       oto.FormatSignedInt16LE,
		// 100 ms buffer — enough to absorb jitter without noticeable latency.
		BufferSize: time.Millisecond * 100,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		return nil, fmt.Errorf("audio: oto: new context: %w", err)
	}
	<-ready

	pr, pw := io.Pipe()
	player := ctx.NewPlayer(pr)
	player.Play()

	return &mobileSpeaker{pw: pw, player: player}, nil
}

func (s *mobileSpeaker) WriteFrame(samples []int16) error {
	buf := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
	}
	_, err := s.pw.Write(buf)
	return err
}

func (s *mobileSpeaker) Close() {
	s.pw.Close()     //nolint:errcheck
	s.player.Close() //nolint:errcheck
}
