package gui

import (
	"encoding/binary"
	"math"
	"sync"
)

// SoundCue identifies a restrained synthesized notification cue.
type SoundCue string

const (
	SoundCueDone       SoundCue = "done"
	SoundCueNeedsInput SoundCue = "needs_input"
	SoundCueAttention  SoundCue = "attention"
)

// SoundConfig controls notification audio cues independently per event kind.
type SoundConfig struct {
	Enabled     bool
	OnDone      bool
	OnInput     bool
	OnAttention bool
}

// DefaultSoundConfig returns a balanced default sound configuration.
func DefaultSoundConfig() SoundConfig {
	return SoundConfig{
		Enabled:     true,
		OnDone:      true,
		OnInput:     true,
		OnAttention: true,
	}
}

const (
	cueSampleRate    = 22050
	cueBitsPerSample = 16
	cueNumChannels   = 1
	maxRecentCues    = 64
)

type pulseSpec struct {
	freqHz     float64
	durationMs int
	amplitude  float64
}

type cueSynthSpec struct {
	first  pulseSpec
	gapMs  int
	second pulseSpec
}

var (
	cueWAVOnce  sync.Once
	cueWAVCache map[SoundCue][]byte
)

func cueSpecFor(cue SoundCue) (cueSynthSpec, bool) {
	switch cue {
	case SoundCueDone:
		// Gentle settling downward fourth (~523 Hz -> 392 Hz, 180ms total).
		return cueSynthSpec{
			first:  pulseSpec{freqHz: 523.25, durationMs: 78, amplitude: 0.24},
			gapMs:  14,
			second: pulseSpec{freqHz: 392.00, durationMs: 88, amplitude: 0.22},
		}, true
	case SoundCueNeedsInput:
		// Attentive rising fourth (~440 Hz -> 587 Hz, 190ms total).
		return cueSynthSpec{
			first:  pulseSpec{freqHz: 440.00, durationMs: 82, amplitude: 0.24},
			gapMs:  16,
			second: pulseSpec{freqHz: 587.33, durationMs: 92, amplitude: 0.25},
		}, true
	case SoundCueAttention:
		// Restrained low downward pair (~349 Hz -> 277 Hz, 210ms total).
		return cueSynthSpec{
			first:  pulseSpec{freqHz: 349.23, durationMs: 92, amplitude: 0.26},
			gapMs:  18,
			second: pulseSpec{freqHz: 277.18, durationMs: 100, amplitude: 0.24},
		}, true
	default:
		return cueSynthSpec{}, false
	}
}

func initCueWAVCache() {
	cueWAVOnce.Do(func() {
		cueWAVCache = map[SoundCue][]byte{
			SoundCueDone:       synthesizeCuePCM(SoundCueDone),
			SoundCueNeedsInput: synthesizeCuePCM(SoundCueNeedsInput),
			SoundCueAttention:  synthesizeCuePCM(SoundCueAttention),
		}
	})
}

func cachedCueWAV(cue SoundCue) []byte {
	initCueWAVCache()
	return cueWAVCache[cue]
}

// SynthesizeCueWAV generates a canonical 16-bit mono 22050Hz RIFF/WAVE payload
// for cue using a smooth Hann/cosine attack-release envelope to prevent clicks.
// Unknown cues return nil.
func SynthesizeCueWAV(cue SoundCue) []byte {
	raw := cachedCueWAV(cue)
	if len(raw) == 0 {
		return nil
	}
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return cp
}

func synthesizeCuePCM(cue SoundCue) []byte {
	spec, ok := cueSpecFor(cue)
	if !ok {
		return nil
	}

	nFirst := (cueSampleRate * spec.first.durationMs) / 1000
	nGap := (cueSampleRate * spec.gapMs) / 1000
	nSecond := (cueSampleRate * spec.second.durationMs) / 1000
	totalSamples := nFirst + nGap + nSecond
	if totalSamples <= 0 {
		return nil
	}

	samples := make([]int16, totalSamples)
	renderRoundedPulse(samples[:nFirst], spec.first)
	renderRoundedPulse(samples[nFirst+nGap:], spec.second)

	return encodePCM16MonoWAV(samples, cueSampleRate)
}

func renderRoundedPulse(dst []int16, p pulseSpec) {
	n := len(dst)
	if n == 0 {
		return
	}
	// Smooth raised-cosine attack (18% of pulse) and gentle cosine release (55% of pulse)
	// so every pulse starts and ends at exact zero without clicks or pops.
	attackN := max(1, int(float64(n)*0.18))
	releaseN := max(1, int(float64(n)*0.55))
	if attackN+releaseN > n {
		releaseN = n - attackN
	}
	releaseStart := n - releaseN

	for i := 0; i < n; i++ {
		var env float64
		switch {
		case i == 0 || i == n-1:
			env = 0
		case i < attackN:
			u := float64(i) / float64(attackN)
			env = 0.5 * (1.0 - math.Cos(math.Pi*u))
		case i >= releaseStart:
			u := float64(i-releaseStart) / float64(max(1, n-1-releaseStart))
			env = 0.5 * (1.0 + math.Cos(math.Pi*u))
		default:
			env = 1.0
		}

		t := float64(i) / float64(cueSampleRate)
		phase := 2.0 * math.Pi * p.freqHz * t
		// Warm fundamental + subtle decaying 2nd harmonic for tactile non-harsh tone.
		progress := float64(i) / float64(n)
		harm2 := 0.12 * (1.0 - 0.7*progress) * math.Sin(2.0*phase)
		val := (math.Sin(phase) + harm2) / 1.12
		scaled := val * env * p.amplitude * 32767.0
		if scaled > 32767.0 {
			scaled = 32767.0
		} else if scaled < -32768.0 {
			scaled = -32768.0
		}
		dst[i] = int16(math.Round(scaled))
	}
}

func encodePCM16MonoWAV(samples []int16, sampleRate uint32) []byte {
	dataSize := uint32(len(samples) * (cueBitsPerSample / 8) * cueNumChannels)
	buf := make([]byte, 44+int(dataSize))

	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], 36+dataSize)
	copy(buf[8:12], "WAVE")

	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // PCM fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // AudioFormat = PCM
	binary.LittleEndian.PutUint16(buf[22:24], cueNumChannels)
	binary.LittleEndian.PutUint32(buf[24:28], sampleRate)
	byteRate := sampleRate * cueNumChannels * (cueBitsPerSample / 8)
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	blockAlign := uint16(cueNumChannels * (cueBitsPerSample / 8))
	binary.LittleEndian.PutUint16(buf[32:34], blockAlign)
	binary.LittleEndian.PutUint16(buf[34:36], cueBitsPerSample)

	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], dataSize)

	off := 44
	for _, s := range samples {
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(s))
		off += 2
	}
	return buf
}

// SoundPlayer plays restrained synthesized notification cues asynchronously.
// In headless mode, it never invokes OS audio APIs and records played cues in
// a bounded ring-like history for deterministic unit tests.
type SoundPlayer struct {
	mu       sync.Mutex
	cfg      SoundConfig
	headless bool
	recent   []SoundCue
}

// NewSoundPlayer constructs a SoundPlayer with the given configuration and headless mode.
func NewSoundPlayer(cfg SoundConfig, headless bool) *SoundPlayer {
	return &SoundPlayer{
		cfg:      cfg,
		headless: headless,
	}
}

// SetConfig updates the player's SoundConfig safely.
func (p *SoundPlayer) SetConfig(cfg SoundConfig) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.cfg = cfg
	p.mu.Unlock()
}

// Config returns the current SoundConfig snapshot.
func (p *SoundPlayer) Config() SoundConfig {
	if p == nil {
		return SoundConfig{}
	}
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	return cfg
}

// SetHeadless switches headless recording mode on or off.
func (p *SoundPlayer) SetHeadless(headless bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.headless = headless
	p.mu.Unlock()
}

// ShouldPlay reports whether cue is enabled under the current SoundConfig.
func (p *SoundPlayer) ShouldPlay(cue SoundCue) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	cfg := p.cfg
	p.mu.Unlock()
	return cueEnabled(cfg, cue)
}

func cueEnabled(cfg SoundConfig, cue SoundCue) bool {
	if !cfg.Enabled {
		return false
	}
	switch cue {
	case SoundCueDone:
		return cfg.OnDone
	case SoundCueNeedsInput:
		return cfg.OnInput
	case SoundCueAttention:
		return cfg.OnAttention
	default:
		return false
	}
}

// Play triggers cue if enabled by SoundConfig. Playback is always non-blocking;
// in headless mode, Play only records the cue in RecentCues().
func (p *SoundPlayer) Play(cue SoundCue) {
	if p == nil {
		return
	}
	wav := cachedCueWAV(cue)
	if len(wav) == 0 {
		return
	}

	p.mu.Lock()
	if !cueEnabled(p.cfg, cue) {
		p.mu.Unlock()
		return
	}
	if len(p.recent) >= maxRecentCues {
		copy(p.recent, p.recent[1:])
		p.recent[len(p.recent)-1] = cue
	} else {
		p.recent = append(p.recent, cue)
	}
	headless := p.headless
	p.mu.Unlock()

	if headless {
		return
	}
	playPlatformSound(cue, wav)
}

// RecentCues returns a copy of the bounded cue playback history (up to 64 entries).
func (p *SoundPlayer) RecentCues() []SoundCue {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.recent) == 0 {
		return nil
	}
	out := make([]SoundCue, len(p.recent))
	copy(out, p.recent)
	return out
}

// ClearRecentCues clears the recorded cue history.
func (p *SoundPlayer) ClearRecentCues() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.recent = nil
	p.mu.Unlock()
}
