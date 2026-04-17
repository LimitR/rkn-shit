# Release Notes

## v51 — Audio engine overhaul (Android)

**Android only.**

- **Critical crash fix:** mic buffer was allocated at 160 samples (`FrameSamples` @8 kHz)
  while the C AAudio callback wrote 960 samples (48 kHz × 20 ms) — a 1 600-byte heap
  overflow that corrupted the Go runtime and caused a hard crash.
- **Audio quality fix:** oto speaker was initialised at 8 000 Hz instead of 48 000 Hz,
  causing incoming audio to play back at 6× the wrong pitch.
- **Codec fix:** Opus encoder/decoder were created with `SampleRate=8000` but received
  48 kHz PCM; decoder output buffer was only 160 samples instead of 960.
- `sync.Pool` added for PCM decode buffers in the `SetOnAudio` callback path to reduce
  GC pressure at 50 frames/sec.

---

## v50 — Mic close signal fix

- `mic_read()` now returns an `int` (0 = ok, 1 = closed) and fills silence on stream
  close so the Go micLoop can detect the condition without reading stale data.
- `mic_close()` sets `gClosed=1` and broadcasts on the condvar *before* stopping the
  stream, preventing `mic_read` from blocking forever after hang-up.
- `ReadFrame()` in Go now propagates the closed error instead of silently returning
  a silence frame.

---

## v49 — AAudio microphone (Android)

- Replaced OpenSL ES microphone with AAudio (`mic_android.c` rewritten from scratch).
- Records at 48 kHz mono, 960-sample frames (20 ms) via data callback.
- `VOICE_COMMUNICATION` input preset enables hardware AEC, NS and AGC on Android 9+.
- NDK stub `libaaudio.so` (API 26) vendored to `internal/audio/libs/android/arm64/`
  so the build does not require NDK API ≥ 26 in the toolchain sysroot.
- Stats goroutine in `webrtc.go` now exits via `s.done` channel, fixing a goroutine
  leak that accumulated across reconnections.

---

## v48 — WebRTC subscriber audio

- Added `tracks` field to `publisherSdpOffer` so the SFU recognises the audio mid.
- Re-added `subscribeParticipant` calls in `UpdateDescription` / `UpsertDescription`
  handlers so remote participants are subscribed automatically on join/update.
- Both fixes are required for the subscriber PC to receive remote audio tracks.

---

## v47 — Initial public build

- Yandex Telemost WebRTC path: publisher + subscriber PeerConnections, trickle ICE.
- VK TURN path: G.711 μ-law steganography, RSA-4096 OAEP session keys.
- X25519 ECDH + AES-256-GCM optional encryption layer for Telemost.
- Encrypted SQLite chat.
- Android arm64 + Linux desktop builds.
