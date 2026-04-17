package audio

import "fmt"

// EmbedLSB embeds b into the 2 least-significant bits of samples in-place.
func EmbedLSB(samples []int16, b []byte) error {
	if len(b)*4 > len(samples) {
		return fmt.Errorf("audio: lsb: %d bytes need %d samples, have %d",
			len(b), len(b)*4, len(samples))
	}
	const mask = ^int16(0x03)
	for i, byt := range b {
		base := i * 4
		samples[base+0] = (samples[base+0] & mask) | int16((byt>>6)&0x03)
		samples[base+1] = (samples[base+1] & mask) | int16((byt>>4)&0x03)
		samples[base+2] = (samples[base+2] & mask) | int16((byt>>2)&0x03)
		samples[base+3] = (samples[base+3] & mask) | int16(byt&0x03)
	}
	return nil
}

// ExtractLSB reads n bytes from the 2 least-significant bits of samples.
func ExtractLSB(samples []int16, n int) ([]byte, error) {
	if n*4 > len(samples) {
		return nil, fmt.Errorf("audio: lsb: extracting %d bytes needs %d samples, have %d",
			n, n*4, len(samples))
	}
	out := make([]byte, n)
	for i := range out {
		base := i * 4
		b0 := byte(samples[base+0] & 0x03)
		b1 := byte(samples[base+1] & 0x03)
		b2 := byte(samples[base+2] & 0x03)
		b3 := byte(samples[base+3] & 0x03)
		out[i] = b0<<6 | b1<<4 | b2<<2 | b3
	}
	return out, nil
}
