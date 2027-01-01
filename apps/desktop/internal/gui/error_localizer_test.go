package gui

import (
	"testing"

	"github.com/xinghe98/skein/apps/desktop/locales"
	"github.com/xinghe98/skein/pkg/protocol"
)

func TestLocalizeRPCError_HarnessUnavailableDetailParity(t *testing.T) {
	en := locales.In("en-US")
	zh := locales.In("zh-CN")

	t.Run("with harness and reason renders localized detail", func(t *testing.T) {
		rpcErr := protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"ACP initialize failed: context deadline exceeded",
			map[string]any{
				"harness": "droid",
				"reason":  "ACP initialize failed: context deadline exceeded",
			},
		)

		gotEn := localizeRPCErrorWith(en, rpcErr)
		wantEn := "Harness droid is unavailable on this host: ACP initialize failed: context deadline exceeded"
		if gotEn != wantEn {
			t.Fatalf("en-US = %q, want %q", gotEn, wantEn)
		}

		gotZh := localizeRPCErrorWith(zh, rpcErr)
		wantZh := "当前主机不可用 Harness：droid（ACP initialize failed: context deadline exceeded）。"
		if gotZh != wantZh {
			t.Fatalf("zh-CN = %q, want %q", gotZh, wantZh)
		}
	})

	t.Run("with reason and missing harness falls back to placeholder", func(t *testing.T) {
		rpcErr := protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"ACP initialize failed: peer disconnected before response",
			map[string]any{
				"reason": "ACP initialize failed: peer disconnected before response",
			},
		)

		gotEn := localizeRPCErrorWith(en, rpcErr)
		wantEn := "Harness ? is unavailable on this host: ACP initialize failed: peer disconnected before response"
		if gotEn != wantEn {
			t.Fatalf("en-US = %q, want %q", gotEn, wantEn)
		}
	})

	t.Run("without reason preserves concise generic message", func(t *testing.T) {
		rpcErr := protocol.NewRPCError(
			protocol.CodeHarnessUnavailable,
			protocol.ErrHarnessUnavailable,
			"opencode unavailable",
			map[string]any{"harness": "opencode"},
		)

		gotEn := localizeRPCErrorWith(en, rpcErr)
		wantEn := "Harness opencode is unavailable on this host."
		if gotEn != wantEn {
			t.Fatalf("en-US = %q, want %q", gotEn, wantEn)
		}

		gotZh := localizeRPCErrorWith(zh, rpcErr)
		wantZh := "当前主机不可用 Harness：opencode。"
		if gotZh != wantZh {
			t.Fatalf("zh-CN = %q, want %q", gotZh, wantZh)
		}
	})
}
