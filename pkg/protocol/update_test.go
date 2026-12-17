package protocol

import (
	"strings"
	"testing"
)

func TestNormalizeSHA256Hex(t *testing.T) {
	raw := strings.Repeat("AB", 32)
	got, ok := NormalizeSHA256Hex("sha256:" + raw)
	if !ok || got != strings.Repeat("ab", 32) {
		t.Fatalf("NormalizeSHA256Hex with prefix = (%q, %v)", got, ok)
	}

	colonHex := "AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99:AA:BB:CC:DD:EE:FF:00:11:22:33:44:55:66:77:88:99"
	got, ok = NormalizeSHA256Hex(colonHex)
	if !ok || len(got) != 64 || strings.Contains(got, ":") {
		t.Fatalf("NormalizeSHA256Hex with colons = (%q, %v)", got, ok)
	}

	if _, ok := NormalizeSHA256Hex("not-hex"); ok {
		t.Fatal("expected invalid hex to be rejected")
	}
	if _, ok := NormalizeSHA256Hex("abcd"); ok {
		t.Fatal("expected short hex to be rejected")
	}
}

func TestSanitizeUpdateFileName(t *testing.T) {
	valid := []string{
		"skein-android-release-0.1.0-100.apk",
		"app-release.apk",
	}
	for _, name := range valid {
		got, ok := SanitizeUpdateFileName(name)
		if !ok || got != name {
			t.Fatalf("expected %q to be valid, got (%q, %v)", name, got, ok)
		}
	}

	invalid := []string{
		"",
		".hidden.apk",
		"../escape.apk",
		"sub/file.apk",
		`sub\file.apk`,
		"bad:name.apk",
		"a..b.apk",
	}
	for _, name := range invalid {
		if got, ok := SanitizeUpdateFileName(name); ok {
			t.Fatalf("expected %q to be rejected, got %q", name, got)
		}
	}
}

func TestIsNewerAppUpdate(t *testing.T) {
	rel := AppUpdateRelease{
		Target:      UpdateTargetAndroid,
		ReleaseID:   "android-release-200",
		VersionName: "0.1.0",
		VersionCode: 200,
	}
	if !IsNewerAppUpdate(1, "0.1.0", rel) {
		t.Fatal("expected versionCode 200 > 1 to be newer even with identical versionName")
	}
	if IsNewerAppUpdate(200, "0.1.0", rel) {
		t.Fatal("expected identical versionCode 200 == 200 not to be newer")
	}
	if IsNewerAppUpdate(250, "0.1.0", rel) {
		t.Fatal("expected lower versionCode 200 < 250 not to be newer")
	}

	semverRel := AppUpdateRelease{
		Target:      UpdateTargetIOS,
		ReleaseID:   "ios-0.2.0",
		VersionName: "0.2.0",
		VersionCode: 0,
	}
	if !IsNewerAppUpdate(0, "0.1.9", semverRel) {
		t.Fatal("expected semver 0.2.0 > 0.1.9 to be newer")
	}
	if IsNewerAppUpdate(0, "0.2.0", semverRel) {
		t.Fatal("expected semver 0.2.0 == 0.2.0 not to be newer")
	}
}

func TestValidateAppUpdateRelease(t *testing.T) {
	valid := AppUpdateRelease{
		Target:      UpdateTargetAndroid,
		Channel:     UpdateChannelRelease,
		ReleaseID:   "android-release-10",
		VersionName: "0.1.0",
		VersionCode: 10,
		FileName:    "skein-android-release-0.1.0-10.apk",
		SizeBytes:   1024,
		SHA256:      strings.Repeat("a", 64),
	}
	if err := ValidateAppUpdateRelease(valid); err != nil {
		t.Fatalf("expected valid release, got %v", err)
	}

	badPath := valid
	badPath.FileName = "../evil.apk"
	if err := ValidateAppUpdateRelease(badPath); err == nil {
		t.Fatal("expected traversal filename to fail validation")
	}

	external := AppUpdateRelease{
		Target:      UpdateTargetIOS,
		ReleaseID:   "ios-testflight-1",
		VersionName: "0.2.0",
		VersionCode: 2,
		ExternalURL: "https://testflight.apple.com/join/example",
	}
	if err := ValidateAppUpdateRelease(external); err != nil {
		t.Fatalf("expected external URL release without local file to pass, got %v", err)
	}
}

func TestDesktopUpdateTargetHelpers(t *testing.T) {
	if got := DesktopUpdateTarget("Windows", "AMD64"); got != UpdateTargetDesktopWindowsAMD64 {
		t.Fatalf("DesktopUpdateTarget(windows/amd64) = %q, want %q", got, UpdateTargetDesktopWindowsAMD64)
	}
	if got := DesktopUpdateTarget("darwin", "arm64"); got != UpdateTargetDesktopDarwinARM64 {
		t.Fatalf("DesktopUpdateTarget(darwin/arm64) = %q, want %q", got, UpdateTargetDesktopDarwinARM64)
	}
	if got := DesktopUpdateTarget("darwin", "amd64"); got != UpdateTargetDesktopDarwinAMD64 {
		t.Fatalf("DesktopUpdateTarget(darwin/amd64) = %q, want %q", got, UpdateTargetDesktopDarwinAMD64)
	}
	if got := DesktopUpdateTarget("linux", "amd64"); got != UpdateTargetDesktopLinuxAMD64 {
		t.Fatalf("DesktopUpdateTarget(linux/amd64) = %q, want %q", got, UpdateTargetDesktopLinuxAMD64)
	}
	if got := DesktopUpdateTarget("", "amd64"); got != "" {
		t.Fatalf("expected empty goos to return empty target, got %q", got)
	}
	if !IsDesktopUpdateTarget(UpdateTargetDesktopWindowsAMD64) || !IsDesktopUpdateTarget("DESKTOP-LINUX-AMD64") {
		t.Fatal("expected desktop targets to be classified as desktop")
	}
	if IsDesktopUpdateTarget(UpdateTargetAndroid) || IsDesktopUpdateTarget(UpdateTargetIOS) {
		t.Fatal("expected mobile targets not to be classified as desktop")
	}
	if CurrentDesktopUpdateTarget() == "" || !IsDesktopUpdateTarget(CurrentDesktopUpdateTarget()) {
		t.Fatalf("CurrentDesktopUpdateTarget() = %q", CurrentDesktopUpdateTarget())
	}
	if CompareUpdateSemver("0.1.4", "0.1.3") <= 0 || CompareUpdateSemver("0.1.3", "0.1.3") != 0 || CompareUpdateSemver("0.1.2", "0.1.3") >= 0 {
		t.Fatal("CompareUpdateSemver ordering mismatch")
	}
}
