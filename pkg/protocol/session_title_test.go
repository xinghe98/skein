package protocol

import "testing"

func TestNormalizeLocaleTag(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"zh-CN", LocaleZhCN},
		{"zh_CN.UTF-8", LocaleZhCN},
		{"zh-Hans-CN", LocaleZhCN},
		{"zh-TW", LocaleZhCN},
		{"ZH", LocaleZhCN},
		{"en-US", LocaleEnUS},
		{"en_GB.UTF-8", LocaleEnUS},
		{"en", LocaleEnUS},
		{"auto", ""},
		{"C", ""},
		{"POSIX", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeLocaleTag(tc.in); got != tc.want {
			t.Errorf("NormalizeLocaleTag(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDeriveSessionAutoTitle(t *testing.T) {
	if got := DeriveSessionAutoTitle("渲染再优化一下，像文件链接应该是超链接形式", nil, LocaleZhCN); got != "渲染再优化一下，像文件链接应该是超链接形式" {
		t.Fatalf("zh prompt title = %q", got)
	}
	if got := DeriveSessionAutoTitle(
		"<context_attachment kind=\"peer_awareness\">ignored</context_attachment>这个地方ui没有对齐，请重新设计",
		nil,
		LocaleZhCN,
	); got != "这个地方ui没有对齐，请重新设计" {
		t.Fatalf("xml stripped zh title = %q", got)
	}
	if got := DeriveSessionAutoTitle(
		"优化 [ThreadTimelineScreen.kt](file:///C:/Users/demo/ThreadTimelineScreen.kt#L1618) 的渲染效果",
		nil,
		LocaleZhCN,
	); got != "优化 ThreadTimelineScreen.…" {
		t.Fatalf("markdown link stripped title = %q", got)
	}
	if got := DeriveSessionAutoTitle(
		"",
		[]ContextAttachment{{Kind: ContextAttachmentFile, Path: "apps/mobile/SessionsScreen.kt"}},
		LocaleZhCN,
	); got != "查看 SessionsScreen.kt" {
		t.Fatalf("zh attachment fallback = %q", got)
	}
	if got := DeriveSessionAutoTitle(
		"",
		[]ContextAttachment{{Kind: ContextAttachmentFile, Path: "apps/mobile/SessionsScreen.kt"}},
		LocaleEnUS,
	); got != "Inspect SessionsScreen.kt" {
		t.Fatalf("en attachment fallback = %q", got)
	}
	if got := DeriveSessionAutoTitle("", nil, LocaleZhCN); got != DefaultTitleZhCN {
		t.Fatalf("zh empty fallback = %q", got)
	}
	if got := DeriveSessionAutoTitle("", nil, LocaleEnUS); got != DefaultTitleEnUS {
		t.Fatalf("en empty fallback = %q", got)
	}
}

func TestShouldAcceptUpstreamAutoTitle(t *testing.T) {
	// 1. zh-CN system locale: reject English upstream title when session already has Chinese title.
	if ShouldAcceptUpstreamAutoTitle("渲染再优化一下，像文件链接应该是超链接形式", "File Link UI Optimization", LocaleZhCN, false) {
		t.Fatal("expected zh-CN session to reject English upstream title")
	}
	// 2. zh-CN system locale: reject "Casual Greeting" even when session is still placeholder or greeting.
	if ShouldAcceptUpstreamAutoTitle("新建会话", "Casual Greeting", LocaleZhCN, false) {
		t.Fatal("expected zh-CN placeholder session to reject English 'Casual Greeting'")
	}
	if ShouldAcceptUpstreamAutoTitle("你好", "Casual Greeting", LocaleZhCN, false) {
		t.Fatal("expected zh-CN greeting session to reject English 'Casual Greeting'")
	}
	// 3. zh-CN system locale: accept genuine Chinese upstream summary.
	if !ShouldAcceptUpstreamAutoTitle("渲染再优化一下，像文件链接应该是超链接形式", "优化文件链接渲染", LocaleZhCN, false) {
		t.Fatal("expected zh-CN session to accept Chinese upstream summary")
	}
	// 4. en-US system locale: accept English upstream summary even if initial fallback was Chinese.
	if !ShouldAcceptUpstreamAutoTitle("渲染再优化一下，像文件链接应该是超链接形式", "File Link UI Optimization", LocaleEnUS, false) {
		t.Fatal("expected en-US session to accept English upstream summary")
	}
	// 5. en-US system locale: reject Chinese upstream title overwriting English title.
	if ShouldAcceptUpstreamAutoTitle("File Link UI Optimization", "优化文件链接渲染", LocaleEnUS, false) {
		t.Fatal("expected en-US session to reject Chinese upstream override")
	}
	// 6. User-locked title (after manual RenameSession): NEVER overwrite in any locale.
	if ShouldAcceptUpstreamAutoTitle("我的自定义名称", "新的自动标题", LocaleZhCN, true) {
		t.Fatal("expected user-locked title to block upstream override")
	}
	if ShouldAcceptUpstreamAutoTitle("My Custom Title", "New Auto Title", LocaleEnUS, true) {
		t.Fatal("expected user-locked English title to block upstream override")
	}
}

func TestShouldAutoNameFromPrompt(t *testing.T) {
	if !ShouldAutoNameFromPrompt("新建会话", "这个地方ui没有对齐，请重新设计", false) {
		t.Fatal("expected placeholder title to auto-name from prompt")
	}
	if !ShouldAutoNameFromPrompt("你好", "这个地方ui没有对齐，请重新设计", false) {
		t.Fatal("expected casual greeting title to upgrade on substantive prompt")
	}
	if ShouldAutoNameFromPrompt("你好", "在吗", false) {
		t.Fatal("expected greeting not to replace greeting")
	}
	if ShouldAutoNameFromPrompt("这个地方ui没有对齐，请重新设计", "再改一下字体", false) {
		t.Fatal("expected existing substantive title to stay stable on follow-up turns")
	}
	if ShouldAutoNameFromPrompt("新建会话", "这个地方ui没有对齐", true) {
		t.Fatal("expected user-locked title to never auto-rename")
	}
}
