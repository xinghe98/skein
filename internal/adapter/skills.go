package adapter

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	maxSkillFileBytes        = 16 * 1024
	maxScannedSkills         = 200
	maxSkillDescriptionRunes = 160
)

// CloneSlashCommands returns a shallow copy of src so callers can safely mutate
// or share the returned slice without aliasing internal adapter state.
func CloneSlashCommands(src []protocol.SlashCommand) []protocol.SlashCommand {
	if src == nil {
		return nil
	}
	out := make([]protocol.SlashCommand, len(src))
	copy(out, src)
	return out
}

// MergeSlashCommands normalizes and merges priority-ordered groups of slash
// commands. Leading '/' prefixes are stripped, empty command names are skipped,
// and duplicates are folded case-insensitively while preserving first-seen order
// and the first occurrence's rich description/hint (enriching empty fields only
// if a later duplicate supplies them).
func MergeSlashCommands(groups ...[]protocol.SlashCommand) []protocol.SlashCommand {
	out := make([]protocol.SlashCommand, 0)
	indexByKey := make(map[string]int)

	for _, group := range groups {
		for _, raw := range group {
			name := normalizeSlashCommandName(raw.Name)
			if name == "" {
				continue
			}
			desc := strings.TrimSpace(raw.Description)
			hint := strings.TrimSpace(raw.InputHint)
			source := strings.TrimSpace(raw.Source)

			key := strings.ToLower(name)
			if idx, exists := indexByKey[key]; exists {
				if out[idx].Description == "" && desc != "" {
					out[idx].Description = desc
				}
				if out[idx].InputHint == "" && hint != "" {
					out[idx].InputHint = hint
				}
				if out[idx].Source == "" && source != "" {
					out[idx].Source = source
				}
				continue
			}

			indexByKey[key] = len(out)
			out = append(out, protocol.SlashCommand{
				Name:        name,
				Description: desc,
				InputHint:   hint,
				Source:      source,
			})
		}
	}
	return out
}

// ScanWorkspaceSkills discovers SKILL.md entries from standard workspace skill
// directories in priority order (<cwd>/.omp/skills, <cwd>/.agents/skills,
// <cwd>/.claude/skills) followed by any caller-supplied extraDirs.
// Missing or unreadable directories/files are ignored without failing.
func ScanWorkspaceSkills(cwd string, extraDirs ...string) []protocol.SlashCommand {
	dirs := make([]string, 0, 3+len(extraDirs))
	if trimmedCwd := strings.TrimSpace(cwd); trimmedCwd != "" {
		dirs = append(dirs,
			filepath.Join(trimmedCwd, ".omp", "skills"),
			filepath.Join(trimmedCwd, ".agents", "skills"),
			filepath.Join(trimmedCwd, ".claude", "skills"),
		)
	}
	for _, rawDir := range extraDirs {
		if expanded := expandUserDir(rawDir); expanded != "" {
			dirs = append(dirs, expanded)
		}
	}

	out := make([]protocol.SlashCommand, 0)
	seenNames := make(map[string]struct{})
	seenDirs := make(map[string]struct{})

	for _, dir := range dirs {
		if len(out) >= maxScannedSkills {
			break
		}
		cleanedDir := filepath.Clean(dir)
		if _, dupDir := seenDirs[cleanedDir]; dupDir {
			continue
		}
		seenDirs[cleanedDir] = struct{}{}

		entries, err := os.ReadDir(cleanedDir)
		if err != nil {
			continue
		}

		for _, entry := range entries {
			if len(out) >= maxScannedSkills {
				break
			}
			skillDir := filepath.Join(cleanedDir, entry.Name())
			if !entry.IsDir() {
				// Support symlinks / junctions pointing to skill directories.
				info, statErr := os.Stat(skillDir)
				if statErr != nil || !info.IsDir() {
					continue
				}
			}

			rawBytes, readErr := readSkillFileLimited(filepath.Join(skillDir, "SKILL.md"), maxSkillFileBytes)
			if readErr != nil {
				continue
			}

			parsedName, parsedDesc := parseSkillFrontmatter(string(rawBytes))
			name := normalizeSlashCommandName(parsedName)
			if name == "" {
				name = normalizeSlashCommandName(entry.Name())
			}
			if name == "" {
				continue
			}

			key := strings.ToLower(name)
			if _, exists := seenNames[key]; exists {
				continue
			}
			seenNames[key] = struct{}{}

			out = append(out, protocol.SlashCommand{
				Name:        name,
				Description: normalizeSkillDescription(parsedDesc),
				Source:      "skill",
			})
		}
	}

	return out
}

func readSkillFileLimited(path string, maxBytes int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

func expandUserDir(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return trimmed
		}
		if trimmed == "~" {
			return home
		}
		return filepath.Join(home, trimmed[2:])
	}
	return trimmed
}

func normalizeSlashCommandName(raw string) string {
	s := strings.TrimSpace(raw)
	s = unquoteYAMLScalar(s)
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "/")
	s = strings.TrimSpace(s)
	return s
}

func normalizeSkillDescription(raw string) string {
	s := strings.TrimSpace(raw)
	s = unquoteYAMLScalar(s)
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	collapsed := strings.Join(fields, " ")
	runes := []rune(collapsed)
	if len(runes) > maxSkillDescriptionRunes {
		return strings.TrimSpace(string(runes[:maxSkillDescriptionRunes-1])) + "…"
	}
	return collapsed
}

func parseSkillFrontmatter(content string) (name, description string) {
	content = strings.TrimPrefix(content, "\uFEFF")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")

	lines := strings.Split(content, "\n")
	start := 0
	for start < len(lines) && strings.TrimSpace(lines[start]) == "" {
		start++
	}
	if start >= len(lines) || strings.TrimSpace(lines[start]) != "---" {
		return "", ""
	}

	end := -1
	for i := start + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" || trimmed == "..." {
			end = i
			break
		}
	}
	if end < 0 {
		return "", ""
	}

	fmLines := lines[start+1 : end]
	for i := 0; i < len(fmLines); i++ {
		line := fmLines[i]
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Only consider top-level keys (column 0) so nested metadata keys cannot shadow top-level fields.
		if line[0] == ' ' || line[0] == '\t' {
			continue
		}
		keyRaw, valRaw, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(keyRaw))
		if key != "name" && key != "description" {
			continue
		}

		val := strings.TrimSpace(valRaw)
		var resolved string
		if val == "" || isYAMLBlockScalar(val) {
			var parts []string
			for i+1 < len(fmLines) {
				next := fmLines[i+1]
				if strings.TrimSpace(next) == "" {
					i++
					continue
				}
				if next[0] != ' ' && next[0] != '\t' {
					break
				}
				i++
				parts = append(parts, strings.TrimSpace(next))
			}
			resolved = strings.Join(parts, " ")
		} else {
			parts := []string{val}
			for i+1 < len(fmLines) {
				next := fmLines[i+1]
				if strings.TrimSpace(next) == "" {
					break
				}
				if next[0] != ' ' && next[0] != '\t' {
					break
				}
				i++
				parts = append(parts, strings.TrimSpace(next))
			}
			resolved = unquoteYAMLScalar(strings.Join(parts, " "))
		}

		switch key {
		case "name":
			if name == "" {
				name = resolved
			}
		case "description":
			if description == "" {
				description = resolved
			}
		}
	}
	return name, description
}

func isYAMLBlockScalar(val string) bool {
	if len(val) == 0 || (val[0] != '|' && val[0] != '>') {
		return false
	}
	for i := 1; i < len(val); i++ {
		c := val[i]
		if c == '#' {
			return true
		}
		if c == '+' || c == '-' || c == ' ' || c == '\t' || (c >= '0' && c <= '9') {
			continue
		}
		return false
	}
	return true
}

func unquoteYAMLScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) < 2 {
		return s
	}
	if s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		replacer := strings.NewReplacer(
			`\"`, `"`,
			`\\`, `\`,
			`\n`, " ",
			`\r`, " ",
			`\t`, " ",
		)
		return replacer.Replace(inner)
	}
	if s[0] == '\'' && s[len(s)-1] == '\'' {
		inner := s[1 : len(s)-1]
		return strings.ReplaceAll(inner, "''", "'")
	}
	return s
}
