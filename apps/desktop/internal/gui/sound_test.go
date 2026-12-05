package gui_test

import (
	"encoding/binary"
	"math"
	"testing"
	"time"

	"github.com/xinghe98/skein/apps/desktop/internal/gui"
)

func TestSynthesizeCueWAVValidHeaderAndRoundedEnvelope(t *testing.T) {
	cues := []struct {
		cue   gui.SoundCue
		minMs int
		maxMs int
	}{
		{gui.SoundCueDone, 160, 210},
		{gui.SoundCueNeedsInput, 170, 220},
		{gui.SoundCueAttention, 190, 240},
	}

	for _, tc := range cues {
		wav := gui.SynthesizeCueWAV(tc.cue)
		if len(wav) <= 44 {
			t.Fatalf("cue %q produced invalid length %d", tc.cue, len(wav))
		}
		if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
			t.Fatalf("cue %q missing RIFF/WAVE magic: %q / %q", tc.cue, wav[0:4], wav[8:12])
		}
		riffSize := binary.LittleEndian.Uint32(wav[4:8])
		if int(riffSize)+8 != len(wav) {
			t.Fatalf("cue %q RIFF size mismatch: header=%d total=%d", tc.cue, riffSize+8, len(wav))
		}
		if string(wav[12:16]) != "fmt " || string(wav[36:40]) != "data" {
			t.Fatalf("cue %q malformed fmt/data chunks", tc.cue)
		}
		audioFmt := binary.LittleEndian.Uint16(wav[20:22])
		channels := binary.LittleEndian.Uint16(wav[22:24])
		sampleRate := binary.LittleEndian.Uint32(wav[24:28])
		bitsPerSample := binary.LittleEndian.Uint16(wav[34:36])
		dataSize := binary.LittleEndian.Uint32(wav[40:44])

		if audioFmt != 1 || channels != 1 || sampleRate != 22050 || bitsPerSample != 16 {
			t.Fatalf("cue %q unexpected PCM format: fmt=%d ch=%d rate=%d bits=%d",
				tc.cue, audioFmt, channels, sampleRate, bitsPerSample)
		}
		if int(dataSize) != len(wav)-44 || dataSize%2 != 0 {
			t.Fatalf("cue %q dataSize=%d does not match payload=%d", tc.cue, dataSize, len(wav)-44)
		}

		numSamples := int(dataSize / 2)
		durMs := (numSamples * 1000) / int(sampleRate)
		if durMs < tc.minMs || durMs > tc.maxMs {
			t.Fatalf("cue %q duration = %dms, want in [%d, %d]ms", tc.cue, durMs, tc.minMs, tc.maxMs)
		}

		samples := make([]int16, numSamples)
		peak := 0
		for i := 0; i < numSamples; i++ {
			s := int16(binary.LittleEndian.Uint16(wav[44+i*2 : 44+i*2+2]))
			samples[i] = s
			abs := int(math.Abs(float64(s)))
			if abs > peak {
				peak = abs
			}
		}

		// Verify smooth non-zero rounded envelope: starts & ends at exact 0 (zero click/pop),
		// with restrained peak amplitude (neither silent nor clipping).
		if samples[0] != 0 || samples[len(samples)-1] != 0 {
			t.Fatalf("cue %q must start and end at 0 to avoid clicks: first=%d last=%d",
				tc.cue, samples[0], samples[len(samples)-1])
		}
		if peak < 2000 || peak > 20000 {
			t.Fatalf("cue %q peak amplitude = %d, want restrained range [2000, 20000]", tc.cue, peak)
		}

		// Returned slice must be a defensive copy (mutating it must not corrupt future calls).
		wav[0] = 'X'
		wav2 := gui.SynthesizeCueWAV(tc.cue)
		if string(wav2[0:4]) != "RIFF" {
			t.Fatalf("cue %q cache was mutated by caller", tc.cue)
		}
	}

	if bad := gui.SynthesizeCueWAV(gui.SoundCue("unknown")); bad != nil {
		t.Fatalf("unknown cue returned %d bytes, want nil", len(bad))
	}
}

func TestSoundPlayerHeadlessRecordingConfigMutingAndNonBlocking(t *testing.T) {
	cfg := gui.DefaultSoundConfig()
	player := gui.NewSoundPlayer(cfg, true)

	start := time.Now()
	player.Play(gui.SoundCueDone)
	player.Play(gui.SoundCueNeedsInput)
	player.Play(gui.SoundCueAttention)
	player.Play(gui.SoundCue("invalid"))
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("headless Play blocked unexpectedly for %v", elapsed)
	}

	got := player.RecentCues()
	want := []gui.SoundCue{gui.SoundCueDone, gui.SoundCueNeedsInput, gui.SoundCueAttention}
	if len(got) != len(want) {
		t.Fatalf("RecentCues() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("RecentCues()[%d] = %q, want %q", i, got[i], want[i])
		}
	}

	// Master mute silences all cues.
	player.ClearRecentCues()
	player.SetConfig(gui.SoundConfig{Enabled: false, OnDone: true, OnInput: true, OnAttention: true})
	player.Play(gui.SoundCueDone)
	player.Play(gui.SoundCueNeedsInput)
	player.Play(gui.SoundCueAttention)
	if len(player.RecentCues()) != 0 {
		t.Fatalf("expected 0 cues when Enabled=false, got %v", player.RecentCues())
	}

	// Per-cue selective muting.
	player.SetConfig(gui.SoundConfig{Enabled: true, OnDone: false, OnInput: true, OnAttention: false})
	player.Play(gui.SoundCueDone)
	player.Play(gui.SoundCueNeedsInput)
	player.Play(gui.SoundCueAttention)
	got = player.RecentCues()
	if len(got) != 1 || got[0] != gui.SoundCueNeedsInput {
		t.Fatalf("selective mute RecentCues() = %v, want [%s]", got, gui.SoundCueNeedsInput)
	}

	// Bounded history caps at 64 entries and keeps the latest cues.
	player.ClearRecentCues()
	player.SetConfig(gui.DefaultSoundConfig())
	for i := 0; i < 80; i++ {
		if i%2 == 0 {
			player.Play(gui.SoundCueDone)
		} else {
			player.Play(gui.SoundCueAttention)
		}
	}
	recent := player.RecentCues()
	if len(recent) != 64 {
		t.Fatalf("bounded RecentCues() len = %d, want 64", len(recent))
	}
	if recent[len(recent)-1] != gui.SoundCueAttention {
		t.Fatalf("last bounded cue = %q, want %q", recent[len(recent)-1], gui.SoundCueAttention)
	}
}
