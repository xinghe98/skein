package gui

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/xinghe98/skein/internal/client"
	"github.com/xinghe98/skein/pkg/protocol"
)

func countPixelsMatchingColorInRect(img *image.RGBA, r ui.Rect, want style.Color, tol int) int {
	exp := want.SRGB()
	x0 := max(img.Bounds().Min.X, int(r.X))
	y0 := max(img.Bounds().Min.Y, int(r.Y))
	x1 := min(img.Bounds().Max.X, int(r.X+r.W))
	y1 := min(img.Bounds().Max.Y, int(r.Y+r.H))
	absDiff := func(a, b uint8) int {
		if a >= b {
			return int(a - b)
		}
		return int(b - a)
	}
	matches := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			if absDiff(c.R, exp.R) <= tol && absDiff(c.G, exp.G) <= tol && absDiff(c.B, exp.B) <= tol {
				matches++
			}
		}
	}
	return matches
}

func rectRightQuarter(outer ui.Rect) ui.Rect {
	w := min(outer.W, float32(48))
	return ui.Rect{
		X: outer.X + outer.W - w,
		Y: outer.Y,
		W: w,
		H: outer.H,
	}
}

func TestDesktopSidebarTrailingReadUnreadApprovalAndCompletedAge(t *testing.T) {
	baseNow := time.Date(2026, 12, 19, 15, 30, 0, 0, time.UTC)

	locales := []struct {
		locale            string
		wantApprovalLabel string
		wantQuestionLabel string
		want5s            string
		want5m            string
		want5h            string
		want5d            string
		wantJustNow       string
		want6s            string
	}{
		{
			locale:            "en-US",
			wantApprovalLabel: "Approval",
			wantQuestionLabel: "Input Required",
			want5s:            "5s ago",
			want5m:            "5m ago",
			want5h:            "5h ago",
			want5d:            "5d ago",
			wantJustNow:       "now",
			want6s:            "6s ago",
		},
		{
			locale:            "zh-CN",
			wantApprovalLabel: "审批",
			wantQuestionLabel: "需要回答",
			want5s:            "5s前",
			want5m:            "5m前",
			want5h:            "5h前",
			want5d:            "5d前",
			wantJustNow:       "刚刚",
			want6s:            "6s前",
		},
	}

	for _, lc := range locales {
		t.Run(lc.locale, func(t *testing.T) {
			curNow := baseNow
			app := New(Options{Headless: true, InitialLocale: lc.locale})
			defer app.Close()
			app.SetNowFuncForTest(func() time.Time { return curNow })

			completed5s := baseNow.Add(-5 * time.Second)
			completed5m := baseNow.Add(-5 * time.Minute)
			completed5h := baseNow.Add(-5 * time.Hour)
			completed5d := baseNow.Add(-5 * 24 * time.Hour)
			completedNow := baseNow.Add(-200 * time.Millisecond)

			thCmdApproval := &threadItem{
				ID:          "sess-appr-cmd",
				ProjectID:   "proj-tr",
				ProjectName: "trail",
				BranchName:  "br-cmd",
				Title:       "Command Approval Row",
				CreatedAt:   baseNow.Add(-10 * time.Minute),
				UpdatedAt:   baseNow.Add(-1 * time.Minute),
				Harness:     protocol.HarnessCodex,
				Status:      protocol.SessionWaitingApproval,
				PendingApproval: &protocol.ApprovalRequest{
					ApprovalID: "appr-cmd-1",
					SessionID:  "sess-appr-cmd",
					Kind:       protocol.ApprovalCommand,
					Command:    "go test ./...",
				},
			}
			thQuestionApproval := &threadItem{
				ID:          "sess-appr-q",
				ProjectID:   "proj-tr",
				ProjectName: "trail",
				BranchName:  "br-q",
				Title:       "Question Approval Row",
				CreatedAt:   baseNow.Add(-10 * time.Minute),
				UpdatedAt:   baseNow.Add(-2 * time.Minute),
				Harness:     protocol.HarnessOMP,
				Status:      protocol.SessionWaitingApproval,
				PendingApproval: &protocol.ApprovalRequest{
					ApprovalID: "appr-q-1",
					SessionID:  "sess-appr-q",
					Kind:       protocol.ApprovalQuestion,
					Title:      "Choose format",
					Questions:  []protocol.QuestionPrompt{{ID: "q1", Question: "Which style?"}},
				},
			}
			thUnreadDone := &threadItem{
				ID:              "sess-unread-done",
				ProjectID:       "proj-tr",
				ProjectName:     "trail",
				BranchName:      "br-unread",
				Title:           "Unread Done Row",
				CreatedAt:       baseNow.Add(-10 * time.Minute),
				UpdatedAt:       completed5m,
				LastCompletedAt: &completed5m,
				Harness:         protocol.HarnessCodex,
				Status:          protocol.SessionIdle,
				Unread:          true,
			}
			thRead5s := &threadItem{
				ID:              "sess-read-5s",
				ProjectID:       "proj-tr",
				ProjectName:     "trail",
				BranchName:      "br-5s",
				Title:           "Read 5s Row",
				CreatedAt:       baseNow.Add(-20 * time.Minute),
				UpdatedAt:       baseNow, // newer rename UpdatedAt must NOT pollute LastCompletedAt
				LastCompletedAt: &completed5s,
				Harness:         protocol.HarnessCodex,
				Status:          protocol.SessionIdle,
				Unread:          false,
			}
			thRead5hFallback := &threadItem{
				ID:              "sess-read-5h",
				ProjectID:       "proj-tr",
				ProjectName:     "trail",
				BranchName:      "br-5h",
				Title:           "Read 5h Fallback Row",
				CreatedAt:       baseNow.Add(-10 * time.Hour),
				UpdatedAt:       completed5h, // LastCompletedAt nil -> falls back to UpdatedAt
				LastCompletedAt: nil,
				Harness:         protocol.HarnessAntigravity,
				Status:          protocol.SessionIdle,
				Unread:          false,
			}
			thRead5d := &threadItem{
				ID:              "sess-read-5d",
				ProjectID:       "proj-tr",
				ProjectName:     "trail",
				BranchName:      "br-5d",
				Title:           "Read 5d Row",
				CreatedAt:       baseNow.Add(-6 * 24 * time.Hour),
				UpdatedAt:       completed5d,
				LastCompletedAt: &completed5d,
				Harness:         protocol.HarnessOpenCode,
				Status:          protocol.SessionIdle,
				Unread:          false,
			}
			thReadNow := &threadItem{
				ID:              "sess-read-now",
				ProjectID:       "proj-tr",
				ProjectName:     "trail",
				BranchName:      "br-now",
				Title:           "Read JustNow Row",
				CreatedAt:       baseNow.Add(-1 * time.Minute),
				UpdatedAt:       completedNow,
				LastCompletedAt: &completedNow,
				Harness:         protocol.HarnessCodex,
				Status:          protocol.SessionIdle,
				Unread:          false,
			}

			app.projects = []*projectGroup{{
				ID:          "proj-tr",
				HostID:      "host-local",
				Name:        "trail",
				HostCapsule: "local",
				Threads: []*threadItem{
					thCmdApproval,
					thQuestionApproval,
					thUnreadDone,
					thRead5s,
					thRead5hFallback,
					thRead5d,
					thReadNow,
				},
			}}
			app.sidebarView = string(client.SidebarGroupProjects)
			app.sidebarSort = string(client.SidebarSortUpdated)
			app.activeThreadID = thRead5s.ID
			app.rebuildFlatThreads()
			app.notifySidebar()
			app.notifyShell()

			tt := ui.NewTester(app.View, 1380, 960)
			tt.Frame()
			img := tt.Image()
			spec := app.currentTheme()

			// 1. Command approval -> 15x15 circular ? stroked in StatusApproval, NO legacy "⚠" text.
			cmdCard, okCmd := tt.AccessByRole(ui.RoleButton, "Command Approval Row")
			if !okCmd {
				t.Fatal("missing Command Approval Row")
			}
			cmdApprRect, okCmdAppr := tt.Find(lc.wantApprovalLabel)
			if !okCmdAppr || !rectStrictlyInside(cmdApprRect, cmdCard.Bounds) {
				t.Fatalf("missing circular approval icon %q inside Command Approval Row; got ok=%v bounds=%+v", lc.wantApprovalLabel, okCmdAppr, cmdApprRect)
			}
			if cmdApprRect.W != 15 || cmdApprRect.H != 15 {
				t.Fatalf("command approval circle size = %.1fx%.1f, want 15x15", cmdApprRect.W, cmdApprRect.H)
			}
			if n := countPixelsMatchingColorInRect(img, cmdApprRect, spec.Tokens.StatusApproval, 18); n < 12 {
				t.Fatalf("expected circular ? icon painted in StatusApproval pixels (>=12), got %d in %+v", n, cmdApprRect)
			}
			if countExactTexts(tt.Texts(), "⚠ "+lc.wantApprovalLabel) > 0 {
				t.Fatalf("must not render legacy text %q", "⚠ "+lc.wantApprovalLabel)
			}

			// 2. Question approval -> 15x15 circular ? stroked in StatusPlan, NO legacy "? " text.
			qCard, okQ := tt.AccessByRole(ui.RoleButton, "Question Approval Row")
			if !okQ {
				t.Fatal("missing Question Approval Row")
			}
			qApprRect, okQAppr := tt.Find(lc.wantQuestionLabel)
			if !okQAppr || !rectStrictlyInside(qApprRect, qCard.Bounds) {
				t.Fatalf("missing circular question icon %q inside Question Approval Row; got ok=%v bounds=%+v", lc.wantQuestionLabel, okQAppr, qApprRect)
			}
			if qApprRect.W != 15 || qApprRect.H != 15 {
				t.Fatalf("question approval circle size = %.1fx%.1f, want 15x15", qApprRect.W, qApprRect.H)
			}
			if n := countPixelsMatchingColorInRect(img, qApprRect, spec.Tokens.StatusPlan, 18); n < 12 {
				t.Fatalf("expected circular ? icon painted in StatusPlan pixels (>=12), got %d in %+v", n, qApprRect)
			}
			if countExactTexts(tt.Texts(), "? "+lc.wantQuestionLabel) > 0 {
				t.Fatalf("must not render legacy text %q", "? "+lc.wantQuestionLabel)
			}

			// 3. Unread done -> right edge paints StatusDone ○✓ pixels and does NOT render "5m ago"/"5m前".
			unreadCard, okUnread := tt.AccessByRole(ui.RoleButton, "Unread Done Row")
			if !okUnread {
				t.Fatal("missing Unread Done Row")
			}
			if tt.HasText(lc.want5m) {
				t.Fatalf("unread done row must keep ○✓ and NOT render completed age %q", lc.want5m)
			}
			if n := countPixelsMatchingColorInRect(img, rectRightQuarter(unreadCard.Bounds), spec.Tokens.StatusDone, 18); n < 12 {
				t.Fatalf("expected StatusDone ○✓ pixels (>=12) on Unread Done Row right edge, got %d", n)
			}

			// 4. Read idle rows -> NO StatusDone ○✓ pixels on right edge; show exact bilingual elapsed completed time.
			for _, tc := range []struct {
				title   string
				wantAge string
			}{
				{"Read 5s Row", lc.want5s},
				{"Read 5h Fallback Row", lc.want5h},
				{"Read 5d Row", lc.want5d},
				{"Read JustNow Row", lc.wantJustNow},
			} {
				card, okCard := tt.AccessByRole(ui.RoleButton, tc.title)
				if !okCard {
					t.Fatalf("missing %q", tc.title)
				}
				ageRect, okAge := tt.Find(tc.wantAge)
				if !okAge || !rectStrictlyInside(ageRect, card.Bounds) {
					t.Fatalf("%q expected completed age %q inside %+v; got ok=%v rect=%+v; texts=%v",
						tc.title, tc.wantAge, card.Bounds, okAge, ageRect, tt.Texts())
				}
				// Verify no green ○✓ icon is painted at right edge of read-idle row.
				if n := countPixelsMatchingColorInRect(img, rectRightQuarter(card.Bounds), spec.Tokens.StatusDone, 12); n > 0 {
					t.Fatalf("%q (read-idle) must NOT paint StatusDone ○✓ icon at right edge, found %d matching pixels", tc.title, n)
				}
			}

			// 5. Advancing clock by 1 second + lightweight age tick updates "5s ago"/"5s前" -> "6s ago"/"6s前".
			curNow = baseNow.Add(1 * time.Second)
			app.NotifySidebarAgeTickForTest()
			tt.Frame()
			if !tt.HasText(lc.want6s) {
				t.Fatalf("expected completed age to tick to %q, texts=%v", lc.want6s, tt.Texts())
			}

			// 6. Toggling Unread Done Row from unread -> read switches rightmost indicator from ○✓ to "5m ago"/"5m前".
			thUnreadDone.Unread = false
			app.notifySidebar()
			tt.Frame()
			if !tt.HasText(lc.want5m) {
				t.Fatalf("expected marking Unread Done Row read to reveal %q; texts=%v", lc.want5m, tt.Texts())
			}

			// 7. Zero reactive hygiene violations.
			if u := tt.Untracked(); len(u) > 0 {
				t.Errorf("untracked signal reads: %v", u)
			}
			if w := tt.OwnedWrites(); len(w) > 0 {
				t.Errorf("owned-scope signal writes: %v", w)
			}
		})
	}
}
