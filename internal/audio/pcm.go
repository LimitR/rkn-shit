package audio

// MicReader is the platform-independent microphone abstraction.
type MicReader interface {
	ReadFrame() ([]int16, error)
	Close()
}

// SpeakerWriter is the platform-independent speaker abstraction.
type SpeakerWriter interface {
	WriteFrame([]int16) error
	Close()
}
