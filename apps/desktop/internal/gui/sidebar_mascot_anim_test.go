package gui

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestSidebarMascotSpriteSheetsDecodeMemoizeAndFrames(t *testing.T) {
	cases := []struct {
		name string
		dot  client.SessionCardStatusDot
		raw  []byte
	}{
		{name: "working", dot: client.SessionCardDotWorking, raw: sidebarMascotWorkingPNG},
		{name: "needs_input", dot: client.SessionCardDotNeedsInput, raw: sidebarMascotNeedsInputPNG},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bmp1 := sidebarMascotBitmap(tc.dot, client.SessionCardMascotMotionBounce)
			if bmp1 == nil {
				t.Fatalf("sidebarMascotBitmap(%q) returned nil", tc.dot)
			}
			w, h := bmp1.Size()
			if w != 512 || h != 128 {
				t.Fatalf("sidebarMascotBitmap(%q).Size() = %dx%d, want 512x128", tc.dot, w, h)
			}
			// sync.Once memoization returns identical bitmap pointer.
			bmp2 := sidebarMascotBitmap(tc.dot, client.SessionCardMascotMotionBounce)
			if bmp2 != bmp1 {
				t.Fatalf("sidebarMascotBitmap(%q) not memoized: %p != %p", tc.dot, bmp2, bmp1)
			}

			// Verify PNG transparency and 4 distinct 128x128 frames.
			decoded, err := png.Decode(bytes.NewReader(tc.raw))
			if err != nil {
				t.Fatalf("png.Decode(%s): %v", tc.name, err)
			}
			b := decoded.Bounds()
			if b.Dx() != 512 || b.Dy() != 128 {
				t.Fatalf("decoded PNG bounds = %dx%d, want 512x128", b.Dx(), b.Dy())
			}
			frameW := b.Dx() / sidebarMascotFrameCount
			framePix := make([][]uint32, sidebarMascotFrameCount)
			for f := 0; f < sidebarMascotFrameCount; f++ {
				transparent := 0
				opaque := 0
				pix := make([]uint32, 0, frameW*b.Dy())
				for y := 0; y < b.Dy(); y++ {
					for x := f * frameW; x < (f+1)*frameW; x++ {
						r, g, bl, a := decoded.At(b.Min.X+x, b.Min.Y+y).RGBA()
						if a == 0 {
							transparent++
						} else if a >= 0x8000 {
							opaque++
						}
						pix = append(pix, (r>>8)<<24|(g>>8)<<16|(bl>>8)<<8|(a>>8))
					}
				}
				if transparent < 500 {
					t.Fatalf("%s frame %d expected transparent background pixels (>=500), got %d", tc.name, f, transparent)
				}
				if opaque < 1000 {
					t.Fatalf("%s frame %d expected opaque character artwork (>=1000 px), got %d", tc.name, f, opaque)
				}
				framePix[f] = pix
			}
			diffBetween0And1 := 0
			for i := range framePix[0] {
				if framePix[0][i] != framePix[1][i] {
					diffBetween0And1++
				}
			}
			if diffBetween0And1 < 50 {
				t.Fatalf("%s expected frame 0 and frame 1 to differ visually, got only %d differing pixels", tc.name, diffBetween0And1)
			}
		})
	}

	if got := sidebarMascotBitmap(client.SessionCardDotNone, client.SessionCardMascotMotionBounce); got != nil {
		t.Fatalf("sidebarMascotBitmap(None) = %v, want nil", got)
	}
	if got := sidebarMascotBitmap(client.SessionCardDotCompletedUnread, client.SessionCardMascotMotionBounce); got != nil {
		t.Fatalf("sidebarMascotBitmap(CompletedUnread) = %v, want nil", got)
	}
}

func TestSidebarMascotPhaseOffsetAndFrameTiming(t *testing.T) {
	if got := sidebarMascotPhaseOffset(""); got != 0 {
		t.Fatalf("sidebarMascotPhaseOffset(\"\") = %d, want 0", got)
	}
	if got := sidebarMascotPhaseOffset("   \t\n "); got != 0 {
		t.Fatalf("sidebarMascotPhaseOffset(whitespace) = %d, want 0", got)
	}

	// Verify exact FNV-1a 32-bit modulo 4 match.
	seenPhases := make(map[int]bool)
	for i := 0; i < 32; i++ {
		id := fmt.Sprintf("sess-%d", i)
		h := fnv.New32a()
		_, _ = h.Write([]byte(id))
		want := int(h.Sum32() % sidebarMascotFrameCount)
		got := sidebarMascotPhaseOffset(id)
		if got != want {
			t.Fatalf("sidebarMascotPhaseOffset(%q) = %d, want %d", id, got, want)
		}
		seenPhases[got] = true
	}
	if len(seenPhases) != sidebarMascotFrameCount {
		t.Fatalf("expected phase offsets to cover all %d frames, saw %v", sidebarMascotFrameCount, seenPhases)
	}

	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	// Deterministic Frame 0 with dy=0 when !animate, reduceMotion, zero time, or non-mascot dot.
	if f, dy := sidebarMascotFrameAndBob(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce, "sess-a", baseNow.Add(210*time.Millisecond), false, false); f != 0 || dy != 0 {
		t.Fatalf("animate=false got (%d, %v), want (0, 0)", f, dy)
	}
	if f, dy := sidebarMascotFrameAndBob(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce, "sess-a", baseNow.Add(210*time.Millisecond), true, true); f != 0 || dy != 0 {
		t.Fatalf("reduceMotion=true got (%d, %v), want (0, 0)", f, dy)
	}
	if f, dy := sidebarMascotFrameAndBob(client.SessionCardDotNeedsInput, client.SessionCardMascotMotionBounce, "sess-a", time.Time{}, true, false); f != 0 || dy != 0 {
		t.Fatalf("zero now got (%d, %v), want (0, 0)", f, dy)
	}
	if f, dy := sidebarMascotFrameAndBob(client.SessionCardDotCompletedUnread, client.SessionCardMascotMotionBounce, "sess-a", baseNow.Add(210*time.Millisecond), true, false); f != 0 || dy != 0 {
		t.Fatalf("non-mascot dot got (%d, %v), want (0, 0)", f, dy)
	}

	// Working cadence: 140ms per frame, wraps modulo 4, |dy| <= 0.55.
	phaseW := sidebarMascotPhaseOffset("sess-working-1")
	for step := 0; step < 8; step++ {
		now := baseNow.Add(time.Duration(step) * sidebarWorkingFrameDuration)
		f, dy := sidebarMascotFrameAndBob(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce, "sess-working-1", now, true, false)
		wantF := (step + phaseW) % sidebarMascotFrameCount
		if f != wantF {
			t.Fatalf("working step %d: frame = %d, want %d", step, f, wantF)
		}
		if math.Abs(float64(dy)) > 0.551 {
			t.Fatalf("working step %d: |dy| = %.4f > 0.55", step, math.Abs(float64(dy)))
		}
	}

	// Needs Input cadence: 190ms per frame, wraps modulo 4, |dy| <= 0.75.
	phaseN := sidebarMascotPhaseOffset("sess-needs-1")
	for step := 0; step < 8; step++ {
		now := baseNow.Add(time.Duration(step) * sidebarNeedsInputFrameDuration)
		f, dy := sidebarMascotFrameAndBob(client.SessionCardDotNeedsInput, client.SessionCardMascotMotionBounce, "sess-needs-1", now, true, false)
		wantF := (step + phaseN) % sidebarMascotFrameCount
		if f != wantF {
			t.Fatalf("needs_input step %d: frame = %d, want %d", step, f, wantF)
		}
		if math.Abs(float64(dy)) > 0.751 {
			t.Fatalf("needs_input step %d: |dy| = %.4f > 0.75", step, math.Abs(float64(dy)))
		}
	}
}

func TestSidebarMascotWorkingLoaderFrameAndBob(t *testing.T) {
	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	// 1. Static / ReduceMotion / zero time deterministically freeze at Frame 0, dy=0.
	if f, dy := mascotWorkingLoaderFrameAndBob(mascotStartingStageSize, baseNow.Add(280*time.Millisecond), false, false); f != 0 || dy != 0 {
		t.Fatalf("animate=false got (%d, %v), want (0, 0)", f, dy)
	}
	if f, dy := mascotWorkingLoaderFrameAndBob(mascotStartingStageSize, baseNow.Add(280*time.Millisecond), true, true); f != 0 || dy != 0 {
		t.Fatalf("reduceMotion=true got (%d, %v), want (0, 0)", f, dy)
	}
	if f, dy := mascotWorkingLoaderFrameAndBob(mascotStartingInlineSize, time.Time{}, true, false); f != 0 || dy != 0 {
		t.Fatalf("zero now got (%d, %v), want (0, 0)", f, dy)
	}

	// 2. 4-frame progression at 140ms per frame (560ms cycle), no phase offset.
	for step := 0; step < 8; step++ {
		now := baseNow.Add(time.Duration(step) * sidebarWorkingFrameDuration)
		f, _ := mascotWorkingLoaderFrameAndBob(mascotStartingStageSize, now, true, false)
		wantF := step % sidebarMascotFrameCount
		if f != wantF {
			t.Fatalf("step %d: frame = %d, want %d", step, f, wantF)
		}
	}

	// 3. Large sizes (>= 40): bobAmp = clamp(size*0.028, 1.2, 2.2), bobPeriod = 1.12s (2x of 560ms).
	largeCases := []struct {
		size    float32
		wantAmp float64
	}{
		{size: 40, wantAmp: 1.2}, // 40 * 0.028 = 1.12 -> clamped to 1.2
		{size: mascotStartingStageCompactSize, wantAmp: 48 * 0.028},
		{size: mascotStartingStageSize, wantAmp: 76 * 0.028},
		{size: 100, wantAmp: 2.2}, // 100 * 0.028 = 2.8 -> clamped to 2.2
	}
	for _, tc := range largeCases {
		// Peak at quarter period: 1.12s / 4 = 280ms.
		_, dyPeak := mascotWorkingLoaderFrameAndBob(tc.size, baseNow.Add(280*time.Millisecond), true, false)
		if math.Abs(float64(dyPeak)-tc.wantAmp) > 1e-3 {
			t.Fatalf("size=%.0f quarter-period dy=%.4f, want %.4f", tc.size, dyPeak, tc.wantAmp)
		}
		// Trough at three-quarter period: 840ms.
		_, dyTrough := mascotWorkingLoaderFrameAndBob(tc.size, baseNow.Add(840*time.Millisecond), true, false)
		if math.Abs(float64(dyTrough)+tc.wantAmp) > 1e-3 {
			t.Fatalf("size=%.0f three-quarter-period dy=%.4f, want %.4f", tc.size, dyTrough, -tc.wantAmp)
		}
		// Full period (1120ms) returns cleanly to 0.
		_, dyFull := mascotWorkingLoaderFrameAndBob(tc.size, baseNow.Add(1120*time.Millisecond), true, false)
		if math.Abs(float64(dyFull)) > 1e-3 {
			t.Fatalf("size=%.0f full-period dy=%.4f, want ~0", tc.size, dyFull)
		}
	}

	// 4. Small sizes (< 40): bobAmp = 0.55, bobPeriod = 0.28s (0.5x of 560ms).
	for _, sz := range []float32{mascotStartingChipSize, mascotStartingInlineSize, mascotStartingButtonSize, 39} {
		// Quarter period: 0.28s / 4 = 70ms.
		_, dyPeak := mascotWorkingLoaderFrameAndBob(sz, baseNow.Add(70*time.Millisecond), true, false)
		if math.Abs(float64(dyPeak)-0.55) > 1e-3 {
			t.Fatalf("small size=%.0f quarter-period dy=%.4f, want 0.55", sz, dyPeak)
		}
		// Three-quarter period: 210ms.
		_, dyTrough := mascotWorkingLoaderFrameAndBob(sz, baseNow.Add(210*time.Millisecond), true, false)
		if math.Abs(float64(dyTrough)+0.55) > 1e-3 {
			t.Fatalf("small size=%.0f three-quarter-period dy=%.4f, want -0.55", sz, dyTrough)
		}
		// Full period: 280ms.
		_, dyFull := mascotWorkingLoaderFrameAndBob(sz, baseNow.Add(280*time.Millisecond), true, false)
		if math.Abs(float64(dyFull)) > 1e-3 {
			t.Fatalf("small size=%.0f full-period dy=%.4f, want ~0", sz, dyFull)
		}
	}
}

// TestSidebarMascotTypingMotionHoldsBodyStill verifies the reply-streaming
// variant: WORKING + typing selects the dedicated typing sheet, cycles frames at
// the working cadence, and never applies the vertical bob; tool runs (bounce)
// keep the original bouncing working sheet.
func TestSidebarMascotTypingMotionHoldsBodyStill(t *testing.T) {
	typing := sidebarMascotBitmap(client.SessionCardDotWorking, client.SessionCardMascotMotionTyping)
	bounce := sidebarMascotBitmap(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce)
	if typing == nil || bounce == nil {
		t.Fatalf("expected both working sheets, got typing=%v bounce=%v", typing, bounce)
	}
	if typing == bounce {
		t.Fatal("typing motion must use the dedicated sidebar_typing sheet, not the bouncing working sheet")
	}
	if w, h := typing.Size(); w != 512 || h != 128 {
		t.Fatalf("typing sheet size = %dx%d, want 512x128", w, h)
	}
	if got := sidebarMascotBitmap(client.SessionCardDotNeedsInput, client.SessionCardMascotMotionTyping); got != sidebarMascotBitmap(client.SessionCardDotNeedsInput, client.SessionCardMascotMotionBounce) {
		t.Fatal("needs-input cards must keep the needs-input sheet regardless of motion")
	}

	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	phase := sidebarMascotPhaseOffset("sess-typing-1")
	sawBob := false
	for step := 0; step < 16; step++ {
		now := baseNow.Add(time.Duration(step) * sidebarWorkingFrameDuration).Add(37 * time.Millisecond)
		f, dy := sidebarMascotFrameAndBob(client.SessionCardDotWorking, client.SessionCardMascotMotionTyping, "sess-typing-1", now, true, false)
		if want := (step + phase) % sidebarMascotFrameCount; f != want {
			t.Fatalf("typing step %d: frame = %d, want %d", step, f, want)
		}
		if dy != 0 {
			t.Fatalf("typing step %d: dy = %v, want 0 (body must stay still while replying)", step, dy)
		}
		if _, bdy := sidebarMascotFrameAndBob(client.SessionCardDotWorking, client.SessionCardMascotMotionBounce, "sess-typing-1", now, true, false); bdy != 0 {
			sawBob = true
		}
	}
	if !sawBob {
		t.Fatal("bounce motion should still apply the vertical micro-bob while tools run")
	}
}

// TestSidebarTypingSheetLocksUpperBody verifies the typing sprite keeps the
// head/torso pixel-identical across frames (only the lower hands band moves),
// and that frame 0 matches the working sheet's resting frame.
func TestSidebarTypingSheetLocksUpperBody(t *testing.T) {
	typing, err := png.Decode(bytes.NewReader(sidebarMascotTypingPNG))
	if err != nil {
		t.Fatalf("decode typing sheet: %v", err)
	}
	working, err := png.Decode(bytes.NewReader(sidebarMascotWorkingPNG))
	if err != nil {
		t.Fatalf("decode working sheet: %v", err)
	}
	b := typing.Bounds()
	if b.Dx() != 512 || b.Dy() != 128 {
		t.Fatalf("typing sheet bounds = %dx%d, want 512x128", b.Dx(), b.Dy())
	}
	frameW := b.Dx() / sidebarMascotFrameCount
	const upperBodyRows = 88
	for f := 1; f < sidebarMascotFrameCount; f++ {
		for y := 0; y < upperBodyRows; y++ {
			for x := 0; x < frameW; x++ {
				if typing.At(x, y) != typing.At(f*frameW+x, y) {
					t.Fatalf("typing frame %d differs from frame 0 at upper-body pixel (%d,%d)", f, x, y)
				}
			}
		}
		lowerDiff := 0
		for y := upperBodyRows; y < b.Dy(); y++ {
			for x := 0; x < frameW; x++ {
				if typing.At(x, y) != typing.At(f*frameW+x, y) {
					lowerDiff++
				}
			}
		}
		if lowerDiff < 50 {
			t.Fatalf("typing frame %d: hands band should animate, only %d differing pixels", f, lowerDiff)
		}
	}
	diffFrame0 := 0
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < frameW; x++ {
			r1, g1, b1, a1 := typing.At(x, y).RGBA()
			r2, g2, b2, a2 := working.At(x, y).RGBA()
			if a1 == 0 && a2 == 0 {
				continue
			}
			if r1>>8 != r2>>8 || g1>>8 != g2>>8 || b1>>8 != b2>>8 || a1>>8 != a2>>8 {
				diffFrame0++
			}
		}
	}
	if diffFrame0 != 0 {
		t.Fatalf("typing frame 0 should equal the working resting frame, %d pixels differ", diffFrame0)
	}
}

func countChangedPixelsInRect(a, b *image.RGBA, r image.Rectangle) int {
	ib := r.Intersect(a.Bounds()).Intersect(b.Bounds())
	diff := 0
	for y := ib.Min.Y; y < ib.Max.Y; y++ {
		for x := ib.Min.X; x < ib.Max.X; x++ {
			if a.RGBAAt(x, y) != b.RGBAAt(x, y) {
				diff++
			}
		}
	}
	return diff
}

func TestSidebarMascotLiveAnimationAndReduceMotion(t *testing.T) {
	baseNow := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	setupApp := func() (*App, *threadItem, *threadItem) {
		app := New(Options{Headless: false, InitialLocale: "en-US"})
		thWork := &threadItem{
			ID:          "sess-live-work",
			ProjectID:   "proj-anim",
			ProjectName: "anim",
			BranchName:  "main",
			Title:       "Live Working Mascot",
			Age:         "now",
			CreatedAt:   baseNow.Add(-2 * time.Minute),
			UpdatedAt:   baseNow.Add(-1 * time.Minute),
			Harness:     protocol.HarnessOMP,
			Status:      protocol.SessionRunning,
		}
		thNeeds := &threadItem{
			ID:          "sess-live-needs",
			ProjectID:   "proj-anim",
			ProjectName: "anim",
			BranchName:  "feat/appr",
			Title:       "Live Needs Input Mascot",
			Age:         "now",
			CreatedAt:   baseNow.Add(-3 * time.Minute),
			UpdatedAt:   baseNow.Add(-2 * time.Minute),
			Harness:     protocol.HarnessCodex,
			Status:      protocol.SessionWaitingApproval,
			PendingApproval: &protocol.ApprovalRequest{
				ApprovalID: "appr-anim-1",
				SessionID:  "sess-live-needs",
				Kind:       protocol.ApprovalCommand,
				Command:    "go test ./...",
			},
		}
		app.projects = []*projectGroup{{
			ID:          "proj-anim",
			HostID:      "host-local",
			Name:        "anim",
			HostCapsule: "local",
			Threads:     []*threadItem{thWork, thNeeds},
		}}
		app.planSteps = nil
		app.activeThreadID = thWork.ID
		app.rebuildFlatThreads()
		app.notifySidebar()
		app.notifyShell()
		return app, thWork, thNeeds
	}

	findMascotRect := func(tt *ui.Tester, cardTitle, statusLabel string) image.Rectangle {
		t.Helper()
		card, ok := tt.AccessByRole(ui.RoleButton, cardTitle)
		if !ok {
			t.Fatalf("missing card %q", cardTitle)
		}
		r, okLabel := tt.Find(statusLabel)
		if !okLabel || !rectStrictlyInside(r, card.Bounds) {
			t.Fatalf("missing status mascot %q inside card %q (card=%+v found=%v rect=%+v)", statusLabel, cardTitle, card.Bounds, okLabel, r)
		}
		if r.W != sidebarMascotSize || r.H != sidebarMascotSize {
			t.Fatalf("mascot %q size = %.1fx%.1f, want %.0fx%.0f", statusLabel, r.W, r.H, sidebarMascotSize, sidebarMascotSize)
		}
		return image.Rect(int(r.X), int(r.Y), int(r.X+r.W), int(r.Y+r.H))
	}

	// 1. Live animation mode advances sprite pixels between frames and settles idle once both become Idle.
	appLive, thWork, thNeeds := setupApp()
	defer appLive.Close()

	ttLive := ui.NewTesterWith(appLive.View, 1280, 760, ui.TesterOptions{Now: baseNow})
	if !ttLive.FrameRequested() && ttLive.Timers() == 0 {
		t.Fatal("expected live sidebar mascots to schedule GPU animation frames")
	}
	workRect := findMascotRect(ttLive, "Live Working Mascot", "Working")
	needsRect := findMascotRect(ttLive, "Live Needs Input Mascot", "Needs input")

	img0 := cloneRGBA(ttLive.Image())
	// Advance 210ms so both Working (140ms) and Needs Input (190ms) step from Frame 0 to Frame 1.
	ttLive.Advance(210 * time.Millisecond)
	img1 := cloneRGBA(ttLive.Image())

	if diff := countChangedPixelsInRect(img0, img1, workRect); diff < 12 {
		t.Fatalf("expected Working mascot pixels to animate between frames inside %v, got only %d changed pixels", workRect, diff)
	}
	if diff := countChangedPixelsInRect(img0, img1, needsRect); diff < 12 {
		t.Fatalf("expected Needs Input mascot pixels to animate between frames inside %v, got only %d changed pixels", needsRect, diff)
	}

	// Once both threads settle idle, animation must stop scheduling frames cleanly.
	thWork.Status = protocol.SessionIdle
	thNeeds.PendingApproval = nil
	thNeeds.Status = protocol.SessionIdle
	appLive.notifySidebar()
	ttLive.Frame()
	ttLive.Advance(500 * time.Millisecond)
	if ttLive.FrameRequested() || ttLive.Timers() > 0 {
		t.Fatalf("expected sidebar mascots to settle idle once SessionIdle; frameReq=%v timers=%d",
			ttLive.FrameRequested(), ttLive.Timers())
	}
	if u := ttLive.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if w := ttLive.OwnedWrites(); len(w) > 0 {
		t.Errorf("owned-scope signal writes: %v", w)
	}
	if se := ttLive.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	if sw := ttLive.StoreWrites(); len(sw) > 0 {
		t.Errorf("outside store writes: %v", sw)
	}

	// 2. ReduceMotion mode holds Frame 0 with 0 pending frames/timers and 0 pixel diff across Advance.
	appRM, _, _ := setupApp()
	defer appRM.Close()

	ttRM := ui.NewTesterWith(appRM.View, 1280, 760, ui.TesterOptions{
		Now:          baseNow,
		ReduceMotion: true,
		Preferences:  ui.Preferences{ReduceMotion: true},
	})
	ttRM.Advance(250 * time.Millisecond)
	if ttRM.FrameRequested() || ttRM.Timers() > 0 {
		t.Fatalf("expected 0 frames/timers under ReduceMotion; frameReq=%v timers=%d",
			ttRM.FrameRequested(), ttRM.Timers())
	}
	rmWorkRect := findMascotRect(ttRM, "Live Working Mascot", "Working")
	rmNeedsRect := findMascotRect(ttRM, "Live Needs Input Mascot", "Needs input")
	rm0 := cloneRGBA(ttRM.Image())
	ttRM.Advance(500 * time.Millisecond)
	ttRM.Frame()
	rm1 := cloneRGBA(ttRM.Image())
	if diff := countChangedPixelsInRect(rm0, rm1, rmWorkRect); diff != 0 {
		t.Fatalf("expected 0 pixel diff on Working mascot under ReduceMotion, got %d", diff)
	}
	if diff := countChangedPixelsInRect(rm0, rm1, rmNeedsRect); diff != 0 {
		t.Fatalf("expected 0 pixel diff on Needs Input mascot under ReduceMotion, got %d", diff)
	}
}

func TestSidebarNestedChildMascotAndMultiHarnessUnreadBadge(t *testing.T) {
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)
	app := New(Options{Headless: true, InitialLocale: "en-US"})
	defer app.Close()

	parentNeedsInput := &threadItem{
		ID:          "sess-parent-needs",
		ProjectID:   "proj-nested",
		ProjectName: "nested",
		BranchName:  "main",
		Title:       "Parent Needs Input",
		Age:         "1m",
		CreatedAt:   now.Add(-5 * time.Minute),
		UpdatedAt:   now.Add(-1 * time.Minute),
		Harness:     protocol.HarnessCodex,
		Status:      protocol.SessionWaitingApproval,
		PendingApproval: &protocol.ApprovalRequest{
			ApprovalID: "appr-nested-1",
			SessionID:  "sess-parent-needs",
			Kind:       protocol.ApprovalCommand,
			Command:    "go test ./...",
		},
	}
	childWorking := &threadItem{
		ID:              "sess-child-work",
		ProjectID:       "proj-nested",
		ProjectName:     "nested",
		ParentSessionID: parentNeedsInput.ID,
		BranchName:      "main",
		Title:           "Child Working",
		Age:             "1m",
		CreatedAt:       now.Add(-4 * time.Minute),
		UpdatedAt:       now.Add(-2 * time.Minute),
		Harness:         protocol.HarnessOMP,
		Status:          protocol.SessionRunning,
	}
	childUnread := &threadItem{
		ID:              "sess-child-unread",
		ProjectID:       "proj-nested",
		ProjectName:     "nested",
		ParentSessionID: parentNeedsInput.ID,
		BranchName:      "main",
		Title:           "Child Unread",
		Age:             "2m",
		CreatedAt:       now.Add(-3 * time.Minute),
		UpdatedAt:       now.Add(-3 * time.Minute),
		Harness:         protocol.HarnessOpenCode,
		Status:          protocol.SessionIdle,
		Unread:          true,
	}
	multiUnread := &threadItem{
		ID:            "sess-multi-unread",
		ProjectID:     "proj-nested",
		ProjectName:   "nested",
		BranchName:    "feat/stack",
		Title:         "Multi Harness Unread",
		Age:           "3m",
		CreatedAt:     now.Add(-2 * time.Minute),
		UpdatedAt:     now.Add(-4 * time.Minute),
		Harness:       protocol.HarnessCodex,
		UsedHarnesses: []protocol.HarnessKind{protocol.HarnessCodex, protocol.HarnessOMP, protocol.HarnessOpenCode},
		Status:        protocol.SessionIdle,
		Unread:        false,
	}

	app.projects = []*projectGroup{{
		ID:          "proj-nested",
		HostID:      "host-local",
		Name:        "nested",
		HostCapsule: "local",
		Threads:     []*threadItem{parentNeedsInput, childWorking, childUnread, multiUnread},
	}}
	app.sidebarView = string(client.SidebarGroupProjects)
	app.sidebarSort = string(client.SidebarSortUpdated)
	app.activeThreadID = multiUnread.ID
	app.rebuildFlatThreads()
	app.notifySidebar()
	app.notifyShell()

	tt := ui.NewTester(app.View, 1380, 900)
	tt.Frame()

	// 1. Parent needs-input card renders 22x22 mascot with right-overlapped 14x14 harness chip.
	parentCard, ok := tt.AccessByRole(ui.RoleButton, "Parent Needs Input")
	if !ok {
		t.Fatal("missing Parent Needs Input card")
	}
	parentMascot, ok := tt.Find("Needs input")
	if !ok || !rectStrictlyInside(parentMascot, parentCard.Bounds) || parentMascot.W != sidebarMascotSize || parentMascot.H != sidebarMascotSize {
		t.Fatalf("Parent Needs Input mascot = ok:%v %+v (card=%+v), want %.0fx%.0f", ok, parentMascot, parentCard.Bounds, sidebarMascotSize, sidebarMascotSize)
	}

	// 2. Nested child working card renders 18x18 mascot with right-overlapped 12x12 harness chip.
	childWorkCard, ok := tt.AccessByRole(ui.RoleButton, "Child Working")
	if !ok {
		t.Fatal("missing Child Working card")
	}
	childMascot, ok := tt.Find("Working")
	if !ok || !rectStrictlyInside(childMascot, childWorkCard.Bounds) || childMascot.W != sidebarMascotNestedSize || childMascot.H != sidebarMascotNestedSize {
		t.Fatalf("Child Working nested mascot = ok:%v %+v (card=%+v), want %.0fx%.0f", ok, childMascot, childWorkCard.Bounds, sidebarMascotNestedSize, sidebarMascotNestedSize)
	}

	// Verify composite width & overlap invariants across normal and compact modes.
	for _, compact := range []bool{false, true} {
		ms, chip, _, firstLeft, topOff, stride := sidebarMascotOverlayMetrics(compact)
		if !(firstLeft > 0 && firstLeft < ms && firstLeft+chip > ms) {
			t.Fatalf("compact=%v invalid horizontal overlap: mascot=%.1f firstLeft=%.1f chip=%.1f", compact, ms, firstLeft, chip)
		}
		if topOff+chip != ms {
			t.Fatalf("compact=%v expected bottom-aligned harness chip: top=%.1f chip=%.1f mascot=%.1f", compact, topOff, chip, ms)
		}
		if got := sidebarMascotCompositeWidth(0, compact); got != ms {
			t.Fatalf("compact=%v compositeWidth(0) = %.1f, want %.1f", compact, got, ms)
		}
		if got := sidebarMascotCompositeWidth(1, compact); got != firstLeft+chip {
			t.Fatalf("compact=%v compositeWidth(1) = %.1f, want %.1f", compact, got, firstLeft+chip)
		}
		if got := sidebarMascotCompositeWidth(2, compact); got != firstLeft+chip+stride {
			t.Fatalf("compact=%v compositeWidth(2) = %.1f, want %.1f", compact, got, firstLeft+chip+stride)
		}
		if got := sidebarMascotCompositeWidth(5, compact); got != firstLeft+chip+2*stride {
			t.Fatalf("compact=%v compositeWidth(5) = %.1f, want %.1f", compact, got, firstLeft+chip+2*stride)
		}
	}

	// 3. Nested child unread card renders 8x8 compact red unread badge.
	childUnreadCard, ok := tt.AccessByRole(ui.RoleButton, "Child Unread")
	if !ok {
		t.Fatal("missing Child Unread card")
	}
	childUnreadBadge, ok := tt.Find("Completed (unread)")
	if !ok || !rectStrictlyInside(childUnreadBadge, childUnreadCard.Bounds) || childUnreadBadge.W != sidebarUnreadBadgeCompactSize || childUnreadBadge.H != sidebarUnreadBadgeCompactSize {
		t.Fatalf("Child Unread nested badge = ok:%v %+v (card=%+v), want %.0fx%.0f", ok, childUnreadBadge, childUnreadCard.Bounds, sidebarUnreadBadgeCompactSize, sidebarUnreadBadgeCompactSize)
	}
	assertPixelMatchesColor(t, tt, childUnreadBadge, app.currentTheme().Tokens.StatusFailed, "Child Unread compact red badge")

	// 4. Multi-harness stack unread card renders 9x9 red unread badge without shifting shortcut badge X.
	multiCard, ok := tt.AccessByRole(ui.RoleButton, "Multi Harness Unread")
	if !ok {
		t.Fatal("missing Multi Harness Unread card")
	}
	multiLeadBefore, okLead := tt.Find(statusDotSlotHint(4))
	if !okLead || !rectStrictlyInside(multiLeadBefore, multiCard.Bounds) {
		t.Fatalf("missing shortcut badge %q inside Multi Harness Unread card", statusDotSlotHint(4))
	}

	childUnread.Unread = false
	multiUnread.Unread = true
	app.notifySidebar()
	tt.Frame()

	multiBadge, ok := tt.Find("Completed (unread)")
	if !ok || !rectStrictlyInside(multiBadge, multiCard.Bounds) || multiBadge.W != sidebarUnreadBadgeSize || multiBadge.H != sidebarUnreadBadgeSize {
		t.Fatalf("Multi Harness Unread badge = ok:%v %+v (card=%+v), want %.0fx%.0f", ok, multiBadge, multiCard.Bounds, sidebarUnreadBadgeSize, sidebarUnreadBadgeSize)
	}
	assertPixelMatchesColor(t, tt, multiBadge, app.currentTheme().Tokens.StatusFailed, "Multi Harness Unread red badge")

	multiLeadAfter, okLeadAfter := tt.Find(statusDotSlotHint(4))
	if !okLeadAfter || multiLeadAfter.X != multiLeadBefore.X {
		t.Fatalf("expected multi-harness stack shortcut badge X unchanged when toggling unread: before=%.1f after=%.1f",
			multiLeadBefore.X, multiLeadAfter.X)
	}
}

func TestSidebarVisualQASnapshotGenerator(t *testing.T) {
	outDir := os.Getenv("SKEIN_WRITE_SIDEBAR_QA_DIR")
	now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

	themes := []struct {
		themeName string
		fileName  string
	}{
		{themeName: "Skein Dark", fileName: "desktop_sidebar_qa_dark.png"},
		{themeName: "Skein Light", fileName: "desktop_sidebar_qa_light.png"},
	}

	for _, tc := range themes {
		t.Run(tc.themeName, func(t *testing.T) {
			app := New(Options{Headless: true, InitialLocale: "en-US"})
			defer app.Close()
			app.setThemePreference(tc.themeName)

			thNeeds := &threadItem{
				ID:          "qa-needs",
				ProjectID:   "proj-qa",
				ProjectName: "skein",
				BranchName:  "feat/mascot-qa",
				Title:       "Needs Input Approval",
				Age:         "1m",
				CreatedAt:   now.Add(-5 * time.Minute),
				UpdatedAt:   now.Add(-1 * time.Minute),
				Harness:     protocol.HarnessCodex,
				Status:      protocol.SessionWaitingApproval,
				PendingApproval: &protocol.ApprovalRequest{
					ApprovalID: "appr-qa-1",
					SessionID:  "qa-needs",
					Kind:       protocol.ApprovalCommand,
					Command:    "go test ./...",
				},
			}
			thWork := &threadItem{
				ID:          "qa-work",
				ProjectID:   "proj-qa",
				ProjectName: "skein",
				BranchName:  "feat/anim",
				Title:       "Working Agent Task",
				Age:         "2m",
				CreatedAt:   now.Add(-4 * time.Minute),
				UpdatedAt:   now.Add(-2 * time.Minute),
				Harness:     protocol.HarnessOMP,
				Status:      protocol.SessionRunning,
			}
			thUnread := &threadItem{
				ID:          "qa-unread",
				ProjectID:   "proj-qa",
				ProjectName: "skein",
				BranchName:  "fix/unread",
				Title:       "Completed Unread Task",
				Age:         "3m",
				CreatedAt:   now.Add(-3 * time.Minute),
				UpdatedAt:   now.Add(-3 * time.Minute),
				Harness:     protocol.HarnessOpenCode,
				Status:      protocol.SessionIdle,
				Unread:      true,
			}
			thMultiUnread := &threadItem{
				ID:            "qa-multi-unread",
				ProjectID:     "proj-qa",
				ProjectName:   "skein",
				BranchName:    "feat/multi",
				Title:         "Multi Harness Unread",
				Age:           "4m",
				CreatedAt:     now.Add(-2 * time.Minute),
				UpdatedAt:     now.Add(-4 * time.Minute),
				Harness:       protocol.HarnessCodex,
				UsedHarnesses: []protocol.HarnessKind{protocol.HarnessCodex, protocol.HarnessOMP},
				Status:        protocol.SessionIdle,
				Unread:        true,
			}
			thRead := &threadItem{
				ID:          "qa-read",
				ProjectID:   "proj-qa",
				ProjectName: "skein",
				BranchName:  "main",
				Title:       "Completed Read Task",
				Age:         "5m",
				CreatedAt:   now.Add(-1 * time.Minute),
				UpdatedAt:   now.Add(-5 * time.Minute),
				Harness:     protocol.HarnessAntigravity,
				Status:      protocol.SessionIdle,
				Unread:      false,
			}

			app.projects = []*projectGroup{{
				ID:          "proj-qa",
				HostID:      "host-local",
				Name:        "skein",
				HostCapsule: "local",
				Threads:     []*threadItem{thNeeds, thWork, thUnread, thMultiUnread, thRead},
			}}
			app.sidebarView = string(client.SidebarGroupProjects)
			app.sidebarSort = string(client.SidebarSortUpdated)
			app.activeThreadID = thRead.ID
			app.rebuildFlatThreads()
			app.notifySidebar()
			app.notifyShell()

			tt := ui.NewTester(app.View, 1280, 760)
			tt.Frame()

			if outDir == "" {
				return
			}
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				t.Fatalf("MkdirAll(%s): %v", outDir, err)
			}
			img := tt.Image()
			crop := image.Rect(0, 0, min(360, img.Bounds().Dx()), min(640, img.Bounds().Dy()))
			sub := img.SubImage(crop)
			outPath := filepath.Join(outDir, tc.fileName)
			f, err := os.Create(outPath)
			if err != nil {
				t.Fatalf("Create(%s): %v", outPath, err)
			}
			defer f.Close()
			if err := png.Encode(f, sub); err != nil {
				t.Fatalf("png.Encode(%s): %v", outPath, err)
			}
			t.Logf("wrote QA snapshot: %s", outPath)
		})
	}
}
