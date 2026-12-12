package adapter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/xinghe98/skein/pkg/protocol"
)

const fingerprintMaxContentBytes = 256 * 1024

// ComputeContextFingerprint computes a deterministic SHA-256 hex digest incorporating:
//   - Resolved canonical binary path, file size, and UTC modification timestamp (nanos)
//   - Existence, size, modtime, and (for files <= 256 KiB) SHA-256 content hash of each config path
//   - Presence and SHA-256 value digest (never raw secret) of each environment variable key
func ComputeContextFingerprint(binPath string, configPaths []string, envKeys []string) string {
	h := sha256.New()

	trimmedBin := strings.TrimSpace(binPath)
	if trimmedBin == "" {
		_, _ = io.WriteString(h, "bin:empty\n")
	} else {
		canon := canonicalizePath(trimmedBin)
		_, _ = fmt.Fprintf(h, "bin:%s\n", canon)
		if info, err := os.Stat(canon); err != nil {
			_, _ = io.WriteString(h, "bin_stat:missing\n")
		} else {
			_, _ = fmt.Fprintf(h, "bin_stat:size=%d;mtime=%d\n", info.Size(), info.ModTime().UTC().UnixNano())
		}
	}

	normCfg := make([]string, 0, len(configPaths))
	seenCfg := make(map[string]struct{}, len(configPaths))
	for _, raw := range configPaths {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if _, dup := seenCfg[p]; dup {
			continue
		}
		seenCfg[p] = struct{}{}
		normCfg = append(normCfg, p)
	}
	sort.Strings(normCfg)

	for _, p := range normCfg {
		_, _ = fmt.Fprintf(h, "cfg:%s\n", p)
		info, err := os.Stat(p)
		if err != nil {
			_, _ = io.WriteString(h, "cfg_stat:missing\n")
			continue
		}
		if info.IsDir() {
			_, _ = fmt.Fprintf(h, "cfg_stat:dir;mtime=%d\n", info.ModTime().UTC().UnixNano())
			continue
		}
		_, _ = fmt.Fprintf(h, "cfg_stat:file;size=%d;mtime=%d\n", info.Size(), info.ModTime().UTC().UnixNano())
		if info.Size() <= fingerprintMaxContentBytes {
			if data, rErr := readFileLimited(p, fingerprintMaxContentBytes); rErr == nil {
				sum := sha256.Sum256(data)
				_, _ = fmt.Fprintf(h, "cfg_sha256:%s\n", hex.EncodeToString(sum[:]))
			}
		}
	}

	normEnv := make([]string, 0, len(envKeys))
	seenEnv := make(map[string]struct{}, len(envKeys))
	for _, raw := range envKeys {
		k := strings.TrimSpace(raw)
		if k == "" {
			continue
		}
		if _, dup := seenEnv[k]; dup {
			continue
		}
		seenEnv[k] = struct{}{}
		normEnv = append(normEnv, k)
	}
	sort.Strings(normEnv)

	for _, k := range normEnv {
		val, ok := os.LookupEnv(k)
		if !ok {
			_, _ = fmt.Fprintf(h, "env:%s=unset\n", k)
			continue
		}
		sum := sha256.Sum256([]byte(val))
		_, _ = fmt.Fprintf(h, "env:%s=set:%s\n", k, hex.EncodeToString(sum[:]))
	}

	return hex.EncodeToString(h.Sum(nil))
}

func canonicalizePath(p string) string {
	clean := filepath.Clean(p)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil && resolved != "" {
		return filepath.Clean(resolved)
	}
	return clean
}

func readFileLimited(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

// NormalizeProviderName maps raw provider slugs to canonical display names.
func NormalizeProviderName(slug string) string {
	trimmed := strings.TrimSpace(slug)
	if trimmed == "" {
		return ""
	}
	switch strings.ToLower(trimmed) {
	case "anthropic":
		return "Anthropic"
	case "openai", "openai-codex":
		return "OpenAI"
	case "google", "google-gemini", "google-vertex", "google-ai", "gemini":
		return "Google"
	case "opencode":
		return "OpenCode"
	case "openrouter":
		return "OpenRouter"
	case "xai", "x-ai":
		return "xAI"
	case "deepseek":
		return "DeepSeek"
	case "magpie":
		return "Magpie"
	case "zhipu", "zhipuai", "z-ai", "zai":
		return "Zhipu"
	case "github-copilot", "github copilot", "copilot":
		return "GitHub Copilot"
	case "mistral":
		return "Mistral"
	case "meta":
		return "Meta"
	case "cohere":
		return "Cohere"
	case "groq":
		return "Groq"
	case "ollama":
		return "Ollama"
	case "perplexity":
		return "Perplexity"
	case "together", "togetherai":
		return "Together"
	case "fireworks":
		return "Fireworks"
	case "bedrock", "aws-bedrock", "amazon-bedrock":
		return "Bedrock"
	case "azure", "azure-openai":
		return "Azure"
	case "moonshot", "kimi":
		return "Moonshot"
	case "qwen", "alibaba":
		return "Qwen"
	case "minimax":
		return "MiniMax"
	case "nvidia":
		return "NVIDIA"
	case "factory", "droid":
		return "Factory"
	default:
		return titleCaseSlug(trimmed)
	}
}

func titleCaseSlug(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	if len(parts) == 0 {
		return ""
	}
	for i, part := range parts {
		runes := []rune(strings.ToLower(part))
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		parts[i] = string(runes)
	}
	return strings.Join(parts, " ")
}

// InferProviderFromModelID derives a canonical provider display name from a model ID
// (checking `<provider>/...` prefix first, then well-known model family prefixes) and
// optionally falls back to its display name.
func InferProviderFromModelID(id, name string) string {
	trimmedID := strings.TrimSpace(id)
	if prov, _, ok := strings.Cut(trimmedID, "/"); ok && strings.TrimSpace(prov) != "" {
		return NormalizeProviderName(prov)
	}
	if p := inferProviderByPrefix(strings.ToLower(trimmedID)); p != "" {
		return p
	}

	trimmedName := strings.TrimSpace(name)
	if trimmedName != "" {
		if prov, rest, ok := strings.Cut(trimmedName, "/"); ok &&
			strings.TrimSpace(prov) != "" &&
			strings.TrimSpace(rest) != "" &&
			!strings.HasSuffix(prov, " ") &&
			!strings.HasPrefix(rest, " ") {
			return NormalizeProviderName(prov)
		}
		if p := inferProviderByPrefix(strings.ToLower(trimmedName)); p != "" {
			return p
		}
	}
	return ""
}

func inferProviderByPrefix(lower string) string {
	if lower == "" {
		return ""
	}
	switch {
	case strings.HasPrefix(lower, "claude"):
		return "Anthropic"
	case strings.HasPrefix(lower, "gemini"), strings.Contains(lower, "orchestrator"):
		return "Google"
	case strings.HasPrefix(lower, "gpt"), isOpenAIOPrefix(lower):
		return "OpenAI"
	case strings.HasPrefix(lower, "grok"):
		return "xAI"
	case strings.HasPrefix(lower, "deepseek"):
		return "DeepSeek"
	case strings.HasPrefix(lower, "glm"):
		return "Zhipu"
	case strings.HasPrefix(lower, "mistral"),
		strings.HasPrefix(lower, "mixtral"),
		strings.HasPrefix(lower, "codestral"),
		strings.HasPrefix(lower, "devstral"),
		strings.HasPrefix(lower, "pixtral"),
		strings.HasPrefix(lower, "ministral"):
		return "Mistral"
	case strings.HasPrefix(lower, "kimi"), strings.HasPrefix(lower, "moonshot"):
		return "Moonshot"
	case strings.HasPrefix(lower, "qwen"), strings.HasPrefix(lower, "qwq"), strings.HasPrefix(lower, "qvq"):
		return "Qwen"
	case strings.HasPrefix(lower, "minimax"), strings.HasPrefix(lower, "abab"):
		return "MiniMax"
	case strings.HasPrefix(lower, "llama"):
		return "Meta"
	case strings.HasPrefix(lower, "nemotron"):
		return "NVIDIA"
	default:
		return ""
	}
}

func isOpenAIOPrefix(lower string) bool {
	for _, prefix := range []string{"o1", "o3", "o4"} {
		if lower == prefix {
			return true
		}
		if strings.HasPrefix(lower, prefix) && len(lower) > len(prefix) {
			next := lower[len(prefix)]
			if next == '-' || next == '_' || next == '.' || next == ' ' {
				return true
			}
		}
	}
	return false
}

// NormalizeEffortLevel maps raw reasoning/thinking effort strings into canonical
// Skein effort levels (`none`, `off`, `minimal`, `low`, `medium`, `high`, `xhigh`,
// `max`, `ultra`). Unrecognized or empty strings return "".
func NormalizeEffortLevel(raw string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(raw)))
	if len(fields) == 0 {
		return ""
	}
	norm := strings.Join(fields, " ")
	switch norm {
	case "none":
		return "none"
	case "off":
		return "off"
	case "minimal", "min":
		return "minimal"
	case "low":
		return "low"
	case "medium", "med":
		return "medium"
	case "high":
		return "high"
	case "xhigh", "x-high", "x_high", "x high", "extra", "extra high", "extra-high", "extra_high", "extrahigh":
		return "xhigh"
	case "max", "maximum":
		return "max"
	case "ultra":
		return "ultra"
	default:
		return ""
	}
}

var effortOrderRank = map[string]int{
	"none":    0,
	"off":     1,
	"minimal": 2,
	"low":     3,
	"medium":  4,
	"high":    5,
	"xhigh":   6,
	"max":     7,
	"ultra":   8,
}

// SortEffortLevels normalizes, deduplicates, and orders effort levels in logical
// ascending intensity (`none < off < minimal < low < medium < high < xhigh < max < ultra`).
func SortEffortLevels(raw []string) []string {
	if len(raw) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		lvl := NormalizeEffortLevel(r)
		if lvl == "" {
			continue
		}
		if _, dup := seen[lvl]; dup {
			continue
		}
		seen[lvl] = struct{}{}
		out = append(out, lvl)
	}
	if len(out) == 0 {
		return nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		return effortOrderRank[out[i]] < effortOrderRank[out[j]]
	})
	return out
}

// IsAuthErrorText reports whether diagnostic text indicates an authentication or
// credential failure from an upstream harness.
func IsAuthErrorText(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	if lower == "" {
		return false
	}
	markers := []string{
		"auth_required",
		"authrequired",
		"auth required",
		"authentication required",
		"authentication failed",
		"not authenticated",
		"unauthenticated",
		"unauthorized",
		"login required",
		"please login",
		"please log in",
		"not logged in",
		"sign in required",
		"please sign in",
		"invalid api key",
		"invalid_api_key",
		"missing api key",
		"no api key",
		"api key required",
		"credentials required",
		"missing credentials",
		"token expired",
		"expired token",
		"session expired",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

// CloneModelInfos returns a deep copy of a ModelInfo slice so callers cannot
// mutate adapter-owned catalog snapshots.
func CloneModelInfos(models []protocol.ModelInfo) []protocol.ModelInfo {
	if len(models) == 0 {
		return nil
	}
	out := make([]protocol.ModelInfo, len(models))
	for i, m := range models {
		m.Efforts = slices.Clone(m.Efforts)
		out[i] = m
	}
	return out
}
