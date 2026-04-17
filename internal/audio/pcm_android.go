//go:build android

package audio

// #cgo LDFLAGS: -L${SRCDIR}/libs/android/arm64 -laaudio -llog
// #include <stdint.h>
//
// int  mic_open(void);
// int  mic_read(int16_t *out);
// void mic_close(void);
import "C"

import (
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"time"
	"unsafe"

	"github.com/ebitengine/oto/v3"
)

// ── Microphone ────────────────────────────────────────────────────────────────

type androidMic struct{}

// OpenMicrophone opens the device microphone via AAudio at 48 kHz, mono.
// ReadFrame returns OpusFrameSamples (960) int16 samples per call.
// Returns an error if mic_open fails (e.g. RECORD_AUDIO permission not granted).
func OpenMicrophone() (MicReader, error) {
	if rc := C.mic_open(); rc != 0 {
		return nil, fmt.Errorf("audio: mic_open failed (rc=%d) — check RECORD_AUDIO permission", int(rc))
	}
	return &androidMic{}, nil
}

func (m *androidMic) ReadFrame() ([]int16, error) {
	buf := make([]int16, OpusFrameSamples)
	if rc := C.mic_read((*C.int16_t)(unsafe.Pointer(&buf[0]))); rc != 0 {
		return nil, fmt.Errorf("audio: mic closed")
	}
	return buf, nil
}

func (m *androidMic) Close() {
	C.mic_close()
}

// ── Speaker ───────────────────────────────────────────────────────────────────

type androidSpeaker struct {
	ctx    *oto.Context // kept alive for the lifetime of the player
	pw     *io.PipeWriter
	player *oto.Player
}

// OpenSpeaker opens the device speaker via oto (AAudio / OpenSL ES).
// Falls back to a silent no-op if oto fails, so the call can still connect.
func OpenSpeaker() (SpeakerWriter, error) {
	op := &oto.NewContextOptions{
		SampleRate:   OpusSampleRate,
		ChannelCount: Channels,
		Format:       oto.FormatSignedInt16LE,
		BufferSize:   100 * time.Millisecond,
	}
	ctx, ready, err := oto.NewContext(op)
	if err != nil {
		log.Printf("audio: oto: new context failed: %v — using silent speaker", err)
		return &androidSilenceSpeaker{}, nil
	}
	<-ready

	pr, pw := io.Pipe()
	player := ctx.NewPlayer(pr)
	player.Play()

	return &androidSpeaker{ctx: ctx, pw: pw, player: player}, nil
}

// androidSilenceSpeaker discards all audio.
type androidSilenceSpeaker struct{}

func (s *androidSilenceSpeaker) WriteFrame(_ []int16) error { return nil }
func (s *androidSilenceSpeaker) Close()                     {}

func (s *androidSpeaker) WriteFrame(samples []int16) error {
	buf := make([]byte, len(samples)*2)
	for i, v := range samples {
		binary.LittleEndian.PutUint16(buf[i*2:], uint16(v))
	}
	_, err := s.pw.Write(buf)
	return err
}

func (s *androidSpeaker) Close() {
	s.pw.Close()     //nolint:errcheck
	s.player.Close() //nolint:errcheck
}
