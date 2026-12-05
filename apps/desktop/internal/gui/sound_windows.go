//go:build windows

package gui

import (
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	winSndAsync     uintptr = 0x0001
	winSndNoDefault uintptr = 0x0002
	winSndMemory    uintptr = 0x0004
)

var (
	winmmDLL      = windows.NewLazySystemDLL("winmm.dll")
	playSoundW    = winmmDLL.NewProc("PlaySoundW")
	ntdllDLL      = windows.NewLazySystemDLL("ntdll.dll")
	rtlMoveMemory = ntdllDLL.NewProc("RtlMoveMemory")

	winCueMemMu   sync.Mutex
	winCueMemAddr = map[SoundCue]uintptr{}
)

// playPlatformSound plays an in-memory WAV cue asynchronously via winmm.dll
// PlaySoundW using lazily allocated OS unmanaged memory so background Windows
// audio playback never holds a pointer into the Go heap.
func playPlatformSound(cue SoundCue, wav []byte) {
	if len(wav) == 0 {
		return
	}
	winCueMemMu.Lock()
	defer winCueMemMu.Unlock()

	if err := playSoundW.Find(); err != nil {
		return
	}

	addr, ok := winCueMemAddr[cue]
	if !ok || addr == 0 {
		if err := rtlMoveMemory.Find(); err != nil {
			return
		}
		mem, err := windows.VirtualAlloc(
			0,
			uintptr(len(wav)),
			windows.MEM_COMMIT|windows.MEM_RESERVE,
			windows.PAGE_READWRITE,
		)
		if err != nil || mem == 0 {
			return
		}
		_, _, _ = rtlMoveMemory.Call(mem, uintptr(unsafe.Pointer(&wav[0])), uintptr(len(wav)))
		runtime.KeepAlive(wav)
		winCueMemAddr[cue] = mem
		addr = mem
	}

	_, _, _ = playSoundW.Call(addr, 0, winSndMemory|winSndAsync|winSndNoDefault)
}
