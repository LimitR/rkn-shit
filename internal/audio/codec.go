package audio

// G.711 μ-law exponent lookup table.
var ulawExpLUT = [256]int{
	0, 0, 1, 1, 2, 2, 2, 2, 3, 3, 3, 3, 3, 3, 3, 3,
	4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4, 4,
	5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5,
	5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5, 5,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6, 6,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
	7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7, 7,
}

const (
	ulawBias = 132
	ulawClip = 32635
)

var ulawDecLUT = [8]int{0, 132, 396, 924, 1980, 4092, 8316, 16764}

func linear2ulaw(s int16) byte {
	v := int(s)
	sign := 0
	if v < 0 {
		v = -v
		sign = 0x80
	}
	if v > ulawClip {
		v = ulawClip
	}
	v += ulawBias
	exp := ulawExpLUT[(v>>7)&0xFF]
	mantissa := (v >> (exp + 3)) & 0x0F
	return byte(^(sign | (exp << 4) | mantissa))
}

func ulaw2linear(u byte) int16 {
	inv := ^u
	sign := inv & 0x80
	exp := (inv >> 4) & 0x07
	mantissa := inv & 0x0F
	sample := ulawDecLUT[exp] + int(mantissa)<<(int(exp)+3)
	if sign != 0 {
		return -int16(sample)
	}
	return int16(sample)
}

// EncodeUlaw converts 16-bit linear PCM samples (8 kHz) to μ-law bytes.
func EncodeUlaw(samples []int16) []byte {
	out := make([]byte, len(samples))
	for i, s := range samples {
		out[i] = linear2ulaw(s)
	}
	return out
}

// DecodeUlaw converts μ-law bytes to 16-bit linear PCM samples (8 kHz).
func DecodeUlaw(data []byte) []int16 {
	out := make([]int16, len(data))
	for i, b := range data {
		out[i] = ulaw2linear(b)
	}
	return out
}

// Downsample48To8 reduces a 48 kHz frame (960 samples) to 8 kHz (160 samples).
func Downsample48To8(samples []int16) []int16 {
	const factor = 6
	out := make([]int16, len(samples)/factor)
	for i := range out {
		var sum int32
		for j := 0; j < factor; j++ {
			sum += int32(samples[i*factor+j])
		}
		out[i] = int16(sum / factor)
	}
	return out
}

// Upsample8To48 expands an 8 kHz frame (160 samples) to 48 kHz (960 samples).
func Upsample8To48(samples []int16) []int16 {
	const factor = 6
	out := make([]int16, len(samples)*factor)
	for i := range samples {
		for j := 0; j < factor; j++ {
			if i+1 < len(samples) {
				t := float64(j) / float64(factor)
				out[i*factor+j] = int16(float64(samples[i])*(1-t) + float64(samples[i+1])*t)
			} else {
				out[i*factor+j] = samples[i]
			}
		}
	}
	return out
}
