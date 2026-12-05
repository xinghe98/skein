//go:build !windows

package gui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

var (
	otherAudioOnce sync.Once
	otherAudioBin  string

	otherCueFilesMu sync.Mutex
	otherCueFiles   = map[SoundCue]string{}

	// Bounded single-slot semaphore prevents overlapping audio bursts from
	// piling up background subprocesses or blocking the UI thread.
	otherAudioSem = make(chan struct{}, 1)
)

func resolvePlatformAudioPlayer() string {
	otherAudioOnce.Do(func() {
		var candidates []string
		if runtime.GOOS == "darwin" {
			candidates = []string{"afplay"}
		} else {
			candidates = []string{"paplay", "pw-play", "aplay"}
		}
		for _, name := range candidates {
			if bin, err := exec.LookPath(name); err == nil && bin != "" {
				otherAudioBin = bin
				return
			}
		}
	})
	return otherAudioBin
}

func ensureCueTempFile(cue SoundCue, wav []byte) string {
	otherCueFilesMu.Lock()
	defer otherCueFilesMu.Unlock()

	if p, ok := otherCueFiles[cue]; ok && p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	dir := filepath.Join(os.TempDir(), "skein-audio")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return ""
	}
	target := filepath.Join(dir, "cue-"+string(cue)+".wav")
	if err := os.WriteFile(target, wav, 0o600); err != nil {
		return ""
	}
	otherCueFiles[cue] = target
	return target
}

func playPlatformSound(cue SoundCue, wav []byte) {
	if len(wav) == 0 {
		return
	}
	bin := resolvePlatformAudioPlayer()
	if bin == "" {
		return
	}
	select {
	case otherAudioSem <- struct{}{}:
	default:
		// Another cue is already playing; drop cleanly without blocking UI.
		return
	}
	go func() {
		defer func() { <-otherAudioSem }()
		wavPath := ensureCueTempFile(cue, wav)
		if wavPath == "" {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = exec.CommandContext(ctx, bin, wavPath).Run()
	}()
}
