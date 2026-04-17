//go:build ios

package audio

// RequestMicrophonePermission is a no-op on iOS — Fyne handles AVAudioSession
// permissions automatically when the app declares NSMicrophoneUsageDescription
// in Info.plist and accesses the microphone for the first time.
func RequestMicrophonePermission() {}
