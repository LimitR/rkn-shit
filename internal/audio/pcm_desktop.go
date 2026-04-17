//go:build !android && !ios

package audio

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gordonklaus/portaudio"
)

const (
	// Увеличиваем буфер для стабильности
	portaudioBufferSize = FrameSamples * 4 // 3840 samples (80ms)
)

// suppressALSANoise временно отключает stderr для подавления шума ALSA
func suppressALSANoise() (restore func()) {
	if runtime.GOOS != "linux" {
		return func() {}
	}
	devNull, err := syscall.Open("/dev/null", syscall.O_WRONLY, 0)
	if err != nil {
		return func() {}
	}
	origFd, err := syscall.Dup(2)
	if err != nil {
		syscall.Close(devNull)
		return func() {}
	}
	syscall.Dup2(devNull, 2)
	syscall.Close(devNull)
	return func() {
		syscall.Dup2(origFd, 2)
		syscall.Close(origFd)
	}
}

type desktopMic struct {
	stream     *portaudio.Stream
	buffer     []float32
	mu         sync.Mutex
	closed     bool
	frameReady chan []int16
	stopCh     chan struct{}
}

// OpenMicrophone открывает микрофон с буферизацией в отдельной горутине
func OpenMicrophone() (MicReader, error) {
	restore := suppressALSANoise()
	err := portaudio.Initialize()
	restore()
	if err != nil {
		return nil, fmt.Errorf("portaudio init: %w", err)
	}

	buffer := make([]float32, FrameSamples)

	stream, err := portaudio.OpenDefaultStream(1, 0, float64(SampleRate), FrameSamples, buffer)
	if err != nil {
		portaudio.Terminate()
		return nil, fmt.Errorf("open stream: %w", err)
	}

	if err := stream.Start(); err != nil {
		stream.Close()
		portaudio.Terminate()
		return nil, fmt.Errorf("start stream: %w", err)
	}

	mic := &desktopMic{
		stream: stream,
		buffer: buffer,
		stopCh: make(chan struct{}),
	}

	log.Printf("microphone opened")
	return mic, nil
}

func openBestInputStream(buf []float32) (*portaudio.Stream, error) {
	// Получаем все устройства
	devices, err := portaudio.Devices()
	if err != nil {
		return nil, err
	}

	// Сначала ищем PulseAudio (самый стабильный)
	for _, d := range devices {
		if strings.Contains(d.Name, "pulse") && d.MaxInputChannels > 0 {
			log.Printf("audio: found PulseAudio input: %s", d.Name)
			streamParams := portaudio.StreamParameters{
				Input: portaudio.StreamDeviceParameters{
					Device:   d,
					Channels: 1,
					Latency:  5 * time.Millisecond,
				},
				SampleRate:      float64(SampleRate),
				FramesPerBuffer: FrameSamples * 4,
			}
			if s, err := portaudio.OpenStream(streamParams, buf); err == nil {
				return s, nil
			}
		}
	}

	// Fallback: ищем любое ALSA устройство
	for _, d := range devices {
		if strings.Contains(d.Name, "hw:") && d.MaxInputChannels > 0 {
			log.Printf("audio: using ALSA input: %s", d.Name)
			streamParams := portaudio.StreamParameters{
				Input: portaudio.StreamDeviceParameters{
					Device:   d,
					Channels: 1,
					Latency:  5 * time.Millisecond,
				},
				SampleRate:      float64(SampleRate),
				FramesPerBuffer: FrameSamples * 4,
			}
			if s, err := portaudio.OpenStream(streamParams, buf); err == nil {
				return s, nil
			}
		}
	}

	// Последний шанс — устройство по умолчанию
	return portaudio.OpenDefaultStream(1, 0, float64(SampleRate), FrameSamples*4, buf)
}

func openBestOutputStream(buf []float32) (*portaudio.Stream, error) {
	devices, err := portaudio.Devices()
	if err != nil {
		return nil, err
	}

	// Сначала PulseAudio
	for _, d := range devices {
		if strings.Contains(d.Name, "pulse") && d.MaxOutputChannels > 0 {
			log.Printf("audio: found PulseAudio output: %s", d.Name)
			streamParams := portaudio.StreamParameters{
				Output: portaudio.StreamDeviceParameters{
					Device:   d,
					Channels: 1,
					Latency:  5 * time.Millisecond,
				},
				SampleRate:      float64(SampleRate),
				FramesPerBuffer: FrameSamples * 4,
			}
			if s, err := portaudio.OpenStream(streamParams, buf); err == nil {
				return s, nil
			}
		}
	}

	// Fallback на ALSA
	for _, d := range devices {
		if strings.Contains(d.Name, "hw:") && d.MaxOutputChannels > 0 {
			log.Printf("audio: using ALSA output: %s", d.Name)
			streamParams := portaudio.StreamParameters{
				Output: portaudio.StreamDeviceParameters{
					Device:   d,
					Channels: 1,
					Latency:  5 * time.Millisecond,
				},
				SampleRate:      float64(SampleRate),
				FramesPerBuffer: FrameSamples * 4,
			}
			if s, err := portaudio.OpenStream(streamParams, buf); err == nil {
				return s, nil
			}
		}
	}

	return portaudio.OpenDefaultStream(0, 1, float64(SampleRate), FrameSamples*4, buf)
}

// readLoop читает данные из PortAudio и отправляет кадры в канал
func (m *desktopMic) readLoop() {
	for {
		select {
		case <-m.stopCh:
			return
		default:
		}

		// Читаем блок из PortAudio
		if err := m.stream.Read(); err != nil {
			select {
			case <-m.stopCh:
				return
			default:
			}
			log.Printf("audio: stream read error: %v — restarting stream", err)
			// Attempt to restart the stream once; if that fails, terminate cleanly.
			m.stream.Stop() //nolint:errcheck
			if startErr := m.stream.Start(); startErr != nil {
				log.Printf("audio: stream restart failed: %v — closing mic", startErr)
				go m.Close()
				return
			}
			continue
		}

		// Конвертируем float32 в int16
		pcm := make([]int16, FrameSamples)
		for i := 0; i < FrameSamples; i++ {
			val := m.buffer[i]
			if val > 1.0 {
				val = 1.0
			} else if val < -1.0 {
				val = -1.0
			}
			pcm[i] = int16(val * 32767)
		}

		// Отправляем в канал (неблокирующе)
		select {
		case m.frameReady <- pcm:
		default:
			// Канал переполнен — очищаем самый старый кадр
			<-m.frameReady
			m.frameReady <- pcm
			log.Printf("audio: frame buffer overflow, dropped old frame")
		}
	}
}

// ReadFrame возвращает следующий аудио-кадр
func (m *desktopMic) ReadFrame() ([]int16, error) {
	if err := m.stream.Read(); err != nil {
		return nil, fmt.Errorf("stream read: %w", err)
	}

	// Конвертируем float32 в int16
	pcm := make([]int16, FrameSamples)
	for i := 0; i < FrameSamples; i++ {
		val := m.buffer[i]
		if val > 1.0 {
			val = 1.0
		} else if val < -1.0 {
			val = -1.0
		}
		pcm[i] = int16(val * 32767)
	}
	return pcm, nil
}

func (m *desktopMic) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return
	}
	m.closed = true
	close(m.stopCh)
	if m.stream != nil {
		m.stream.Stop()
		m.stream.Close()
	}
	portaudio.Terminate()
	log.Printf("audio: microphone closed")
}

// ========== SPEAKER ==========

type desktopSpeaker struct {
	stream     *portaudio.Stream
	buffer     []float32
	playbackCh chan []int16
	stopCh     chan struct{}
	mu         sync.Mutex
	closed     bool
}

// OpenSpeaker открывает динамик с буферизацией
func OpenSpeaker() (SpeakerWriter, error) {
	restore := suppressALSANoise()
	err := portaudio.Initialize()
	restore()
	if err != nil {
		return nil, fmt.Errorf("portaudio init: %w", err)
	}

	buffer := make([]float32, FrameSamples)

	stream, err := portaudio.OpenDefaultStream(0, 1, float64(SampleRate), FrameSamples, buffer)
	if err != nil {
		portaudio.Terminate()
		return nil, fmt.Errorf("open stream: %w", err)
	}

	if err := stream.Start(); err != nil {
		stream.Close()
		portaudio.Terminate()
		return nil, fmt.Errorf("start stream: %w", err)
	}

	speaker := &desktopSpeaker{
		stream: stream,
		buffer: buffer,
		stopCh: make(chan struct{}),
	}

	log.Printf("speaker opened")
	return speaker, nil
}

// writeLoop воспроизводит звук из канала
func (s *desktopSpeaker) writeLoop() {
	var pendingFrames [][]int16

	for {
		select {
		case <-s.stopCh:
			return
		case frame := <-s.playbackCh:
			pendingFrames = append(pendingFrames, frame)

			// Накопим несколько кадров для плавности
			if len(pendingFrames) < 3 {
				continue
			}

			// Объединяем кадры в один буфер
			totalSamples := len(pendingFrames) * FrameSamples
			if totalSamples > portaudioBufferSize {
				totalSamples = portaudioBufferSize
			}

			// Конвертируем в float32
			idx := 0
			for _, f := range pendingFrames {
				for _, sample := range f {
					if idx >= totalSamples {
						break
					}
					s.buffer[idx] = float32(sample) / 32767.0
					idx++
				}
				if idx >= totalSamples {
					break
				}
			}

			// Заполняем остаток тишиной
			for idx < portaudioBufferSize {
				s.buffer[idx] = 0
				idx++
			}

			// Отправляем в PortAudio
			if err := s.stream.Write(); err != nil {
				log.Printf("audio: speaker write error: %v", err)
			}

			// Очищаем буфер
			pendingFrames = nil
		}
	}
}

// WriteFrame добавляет аудио-кадр в очередь воспроизведения
func (s *desktopSpeaker) WriteFrame(samples []int16) error {
	select {
	case s.playbackCh <- samples:
	default:
		// Переполнение — очищаем очередь
		<-s.playbackCh
		s.playbackCh <- samples
	}
	return nil
}

func (s *desktopSpeaker) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.stopCh)
	if s.stream != nil {
		s.stream.Stop()
		s.stream.Close()
	}
	portaudio.Terminate()
	log.Printf("audio: speaker closed")
}
