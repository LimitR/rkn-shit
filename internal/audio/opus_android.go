//go:build android

package audio

// #cgo CFLAGS: -I${SRCDIR}/libs/android/include
// #cgo arm64 LDFLAGS: -L${SRCDIR}/libs/android/arm64 -lopus
//
// #include <opus.h>
// #include <stdlib.h>
import "C"

import (
	"fmt"
	"unsafe"
)

// OpusEncoder encodes PCM int16 samples to Opus frames.
type OpusEncoder struct {
	enc *C.OpusEncoder
}

// OpusDecoder decodes Opus frames to PCM int16 samples.
type OpusDecoder struct {
	dec *C.OpusDecoder
}

func NewOpusEncoder() (*OpusEncoder, error) {
	var errCode C.int
	enc := C.opus_encoder_create(
		C.opus_int32(OpusSampleRate),
		C.int(Channels),
		C.OPUS_APPLICATION_VOIP,
		&errCode,
	)
	if errCode != C.OPUS_OK {
		return nil, fmt.Errorf("opus_encoder_create: %d", int(errCode))
	}
	return &OpusEncoder{enc: enc}, nil
}

func NewOpusDecoder() (*OpusDecoder, error) {
	var errCode C.int
	dec := C.opus_decoder_create(
		C.opus_int32(OpusSampleRate),
		C.int(Channels),
		&errCode,
	)
	if errCode != C.OPUS_OK {
		return nil, fmt.Errorf("opus_decoder_create: %d", int(errCode))
	}
	return &OpusDecoder{dec: dec}, nil
}

// Encode encodes one frame of PCM samples to Opus. Returns bytes written.
func (e *OpusEncoder) Encode(pcm []int16, out []byte) (int, error) {
	if len(pcm) == 0 || len(out) == 0 {
		return 0, fmt.Errorf("empty buffer")
	}
	n := C.opus_encode(
		e.enc,
		(*C.opus_int16)(unsafe.Pointer(&pcm[0])),
		C.int(len(pcm)),
		(*C.uchar)(unsafe.Pointer(&out[0])),
		C.opus_int32(len(out)),
	)
	if n < 0 {
		return 0, fmt.Errorf("opus_encode: %d", int(n))
	}
	return int(n), nil
}

// Decode decodes one Opus packet to PCM. Returns samples decoded per channel.
func (d *OpusDecoder) Decode(data []byte, out []int16) (int, error) {
	if len(data) == 0 || len(out) == 0 {
		return 0, fmt.Errorf("empty buffer")
	}
	n := C.opus_decode(
		d.dec,
		(*C.uchar)(unsafe.Pointer(&data[0])),
		C.opus_int32(len(data)),
		(*C.opus_int16)(unsafe.Pointer(&out[0])),
		C.int(len(out)),
		0,
	)
	if n < 0 {
		return 0, fmt.Errorf("opus_decode: %d", int(n))
	}
	return int(n), nil
}
