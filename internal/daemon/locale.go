package daemon

import (
	"os"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

// DetectSystemLocale detects the host OS system language and normalizes it to
// Skein's supported title locales ("zh-CN" or "en-US").
func DetectSystemLocale() string {
	if loc := detectPlatformSystemLocale(); loc != "" {
		return loc
	}
	if loc := detectEnvLocale(); loc != "" {
		return loc
	}
	return protocol.LocaleEnUS
}

func detectEnvLocale() string {
	for _, key := range []string{"SKEIN_LOCALE", "LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		raw := strings.TrimSpace(os.Getenv(key))
		if raw == "" {
			continue
		}
		// LANGUAGE may be a colon-separated list such as "zh_CN:en_US".
		for _, part := range strings.Split(raw, ":") {
			if norm := protocol.NormalizeLocaleTag(part); norm != "" {
				return norm
			}
		}
	}
	return ""
}
