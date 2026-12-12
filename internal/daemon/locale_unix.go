//go:build !windows

package daemon

import (
	"context"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

func detectPlatformSystemLocale() string {
	if envLoc := detectEnvLocale(); envLoc != "" {
		return envLoc
	}
	if runtime.GOOS == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		defer cancel()
		if out, err := exec.CommandContext(ctx, "defaults", "read", "-g", "AppleLocale").Output(); err == nil {
			if norm := protocol.NormalizeLocaleTag(strings.TrimSpace(string(out))); norm != "" {
				return norm
			}
		}
	}
	return ""
}
