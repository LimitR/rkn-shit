//go:build !android && !ios

package audio

// RequestMicrophonePermission is a no-op on desktop — the OS handles permissions
// via system audio settings rather than a runtime dialog.
func RequestMicrophonePermission() {}
