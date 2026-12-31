package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

type swiftCallSite struct {
	Offset int
	Args   []string
}

var (
	skeinStrConstRe   = regexp.MustCompile(`(?m)^\s*public\s+static\s+let\s+([A-Za-z_][A-Za-z0-9_]*)\s*:\s*String\s*=\s*"([^"]+)"`)
	skeinKeyIdentRe   = regexp.MustCompile(`^SkeinStr\.([A-Za-z_][A-Za-z0-9_]*)$`)
	skeinKeyLiteralRe = regexp.MustCompile(`^"([^"\n]+)"$`)
)

func isSwiftIdentByte(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func skipSwiftLineComment(src string, i int) int {
	for i < len(src) && src[i] != '\n' {
		i++
	}
	return i
}

// skipSwiftBlockComment skips a block comment whose opening "/*" ends at i-2 (i points after "/*").
func skipSwiftBlockComment(src string, i int) int {
	depth := 1
	for i < len(src) && depth > 0 {
		if i+1 < len(src) && src[i] == '/' && src[i+1] == '*' {
			depth++
			i += 2
			continue
		}
		if i+1 < len(src) && src[i] == '*' && src[i+1] == '/' {
			depth--
			i += 2
			if depth == 0 {
				return i
			}
			continue
		}
		i++
	}
	return i
}

func skipSwiftBalancedParens(src string, openIdx int) int {
	_, end := parseSwiftCallArgs(src, openIdx)
	return end
}

func skipSwiftStringLiteral(src string, i int) int {
	// Multiline string literal """..."""
	if i+2 < len(src) && src[i+1] == '"' && src[i+2] == '"' {
		j := i + 3
		for j < len(src) {
			if src[j] == '\\' {
				if j+1 < len(src) && src[j+1] == '(' {
					j = skipSwiftBalancedParens(src, j+1)
				} else {
					j += 2
				}
				continue
			}
			if j+2 < len(src) && src[j] == '"' && src[j+1] == '"' && src[j+2] == '"' {
				return j + 3
			}
			j++
		}
		return j
	}
	j := i + 1
	for j < len(src) {
		switch src[j] {
		case '\\':
			if j+1 < len(src) && src[j+1] == '(' {
				j = skipSwiftBalancedParens(src, j+1)
			} else {
				j += 2
			}
		case '"':
			return j + 1
		case '\n':
			return j
		default:
			j++
		}
	}
	return j
}

// parseSwiftCallArgs parses a balanced (...) argument list starting at src[openParen] == '('.
// Top-level commas split arguments; string literals (including \(interpolation) and nested
// ()/[]/{} expressions do not split arguments. Comments are skipped cleanly.
func parseSwiftCallArgs(src string, openParen int) ([]string, int) {
	var parts []string
	var cur strings.Builder
	paren, bracket, brace := 1, 0, 0
	j := openParen + 1
	flush := func(force bool) {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" || force {
			parts = append(parts, s)
		}
	}
	for j < len(src) {
		c := src[j]
		if c == '/' && j+1 < len(src) && src[j+1] == '/' {
			j = skipSwiftLineComment(src, j+2)
			cur.WriteByte(' ')
			continue
		}
		if c == '/' && j+1 < len(src) && src[j+1] == '*' {
			j = skipSwiftBlockComment(src, j+2)
			cur.WriteByte(' ')
			continue
		}
		if c == '"' {
			end := skipSwiftStringLiteral(src, j)
			cur.WriteString(src[j:end])
			j = end
			continue
		}
		switch c {
		case '(':
			paren++
		case ')':
			paren--
			if paren == 0 {
				flush(len(parts) > 0)
				return parts, j + 1
			}
		case '[':
			bracket++
		case ']':
			bracket--
		case '{':
			brace++
		case '}':
			brace--
		case ',':
			if paren == 1 && bracket == 0 && brace == 0 {
				flush(true)
				j++
				continue
			}
		}
		cur.WriteByte(c)
		j++
	}
	return parts, j
}

func splitSwiftTopLevelList(s string) []string {
	parts, _ := parseSwiftCallArgs("("+s+")", 0)
	out := parts[:0]
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, strings.TrimSpace(p))
		}
	}
	return out
}

// swiftStringInterpolationRanges returns [start, end) source ranges inside \(...) interpolations
// of the string literal starting at src[start] (src[start] == '"'), plus the end offset of the literal.
func swiftStringInterpolationRanges(src string, start int) ([][2]int, int) {
	var ranges [][2]int
	isMulti := start+2 < len(src) && src[start+1] == '"' && src[start+2] == '"'
	i := start + 1
	if isMulti {
		i = start + 3
	}
	for i < len(src) {
		if src[i] == '\\' {
			if i+1 < len(src) && src[i+1] == '(' {
				exprStart := i + 2
				after := skipSwiftBalancedParens(src, i+1)
				exprEnd := after - 1
				if exprEnd >= exprStart {
					ranges = append(ranges, [2]int{exprStart, exprEnd})
				}
				i = after
				continue
			}
			i += 2
			continue
		}
		if isMulti {
			if i+2 < len(src) && src[i] == '"' && src[i+1] == '"' && src[i+2] == '"' {
				return ranges, i + 3
			}
			i++
			continue
		}
		if src[i] == '"' || src[i] == '\n' {
			return ranges, i + 1
		}
		i++
	}
	return ranges, i
}

func findSwiftCalls(src string, kind string) []swiftCallSite {
	var sites []swiftCallSite
	i := 0
	for i < len(src) {
		c := src[i]
		if c == '/' && i+1 < len(src) && src[i+1] == '/' {
			i = skipSwiftLineComment(src, i+2)
			continue
		}
		if c == '/' && i+1 < len(src) && src[i+1] == '*' {
			i = skipSwiftBlockComment(src, i+2)
			continue
		}
		if c == '"' {
			// Also scan inside \( ... ) string interpolations, where skeinTr(...) is often embedded.
			ranges, end := swiftStringInterpolationRanges(src, i)
			for _, r := range ranges {
				for _, sub := range findSwiftCalls(src[r[0]:r[1]], kind) {
					sub.Offset += r[0]
					sites = append(sites, sub)
				}
			}
			i = end
			continue
		}
		openParen := -1
		if kind == "skeinTr" {
			if strings.HasPrefix(src[i:], "skeinTr") && (i == 0 || !isSwiftIdentByte(src[i-1])) {
				// Skip function declaration `func skeinTr(...)`.
				prefix := strings.TrimRight(src[:i], " \t\r\n")
				if !strings.HasSuffix(prefix, "func") {
					k := i + len("skeinTr")
					for k < len(src) && (src[k] == ' ' || src[k] == '\t' || src[k] == '\r' || src[k] == '\n') {
						k++
					}
					if k < len(src) && src[k] == '(' {
						openParen = k
					}
				}
			}
		} else if kind == "key" {
			if strings.HasPrefix(src[i:], ".key") {
				k := i + len(".key")
				for k < len(src) && (src[k] == ' ' || src[k] == '\t' || src[k] == '\r' || src[k] == '\n') {
					k++
				}
				if k < len(src) && src[k] == '(' {
					openParen = k
				}
			}
		}
		if openParen >= 0 {
			args, _ := parseSwiftCallArgs(src, openParen)
			sites = append(sites, swiftCallSite{Offset: i, Args: args})
			i = openParen + 1
			continue
		}
		i++
	}
	return sites
}

func resolveSkeinKeyExpr(expr string, sym2key, catalog map[string]string) (string, bool) {
	expr = strings.TrimSpace(expr)
	if m := skeinKeyIdentRe.FindStringSubmatch(expr); m != nil {
		if key, ok := sym2key[m[1]]; ok {
			if _, exists := catalog[key]; exists {
				return key, true
			}
		}
		return "", false
	}
	if m := skeinKeyLiteralRe.FindStringSubmatch(expr); m != nil {
		if _, exists := catalog[m[1]]; exists {
			return m[1], true
		}
	}
	return "", false
}

// requiredTemplateArgs mirrors SkeinStringCatalog.formatTemplate placeholder consumption:
// positional %N$s/%N$d requires at least N args, {N} requires at least N+1 args, and sequential
// %s/%d consume seqIndex = 0,1,...,seqCount-1 independently of positional placeholders. %% is an
// escaped percent and consumes no argument.
func requiredTemplateArgs(template string) int {
	clean := strings.ReplaceAll(template, "%%", "")
	posMax, curlyMax, seqCount := 0, 0, 0
	for i := 0; i < len(clean); {
		c := clean[i]
		if c == '%' && i+1 < len(clean) {
			next := clean[i+1]
			if next == 's' || next == 'd' {
				seqCount++
				i += 2
				continue
			}
			if next >= '0' && next <= '9' {
				j := i + 1
				n := 0
				for j < len(clean) && clean[j] >= '0' && clean[j] <= '9' {
					n = n*10 + int(clean[j]-'0')
					if n > 1_000_000 {
						n = 1_000_000
					}
					j++
				}
				if j+1 < len(clean) && clean[j] == '$' && (clean[j+1] == 's' || clean[j+1] == 'd') {
					if n > posMax {
						posMax = n
					}
					i = j + 2
					continue
				}
			}
		} else if c == '{' {
			j := i + 1
			n := 0
			digits := 0
			for j < len(clean) && clean[j] >= '0' && clean[j] <= '9' {
				n = n*10 + int(clean[j]-'0')
				if n > 1_000_000 {
					n = 1_000_000
				}
				j++
				digits++
			}
			if digits > 0 && j < len(clean) && clean[j] == '}' {
				if n+1 > curlyMax {
					curlyMax = n + 1
				}
				i = j + 1
				continue
			}
		}
		i++
	}
	req := posMax
	if curlyMax > req {
		req = curlyMax
	}
	if seqCount > req {
		req = seqCount
	}
	return req
}

func countDotKeyArrayArgs(args []string) (int, bool) {
	if len(args) <= 1 {
		return 0, true
	}
	second := strings.TrimSpace(args[1])
	if len(second) >= 2 && second[0] == '[' && second[len(second)-1] == ']' {
		return len(splitSwiftTopLevelList(second[1 : len(second)-1])), true
	}
	// Second parameter is a non-literal [String] expression; static count unknown, skip.
	return 0, false
}

func findI18nPlaceholderViolationsInSource(relPath, src string, catalog, sym2key map[string]string) []string {
	var out []string
	for _, site := range findSwiftCalls(src, "skeinTr") {
		if len(site.Args) < 2 {
			continue
		}
		key, ok := resolveSkeinKeyExpr(site.Args[1], sym2key, catalog)
		if !ok {
			continue
		}
		tmpl := catalog[key]
		nArgs := len(site.Args) - 2
		req := requiredTemplateArgs(tmpl)
		// With 0 args skeinTr returns SkeinStringCatalog.raw directly, leaving %% unescaped too.
		if nArgs < req || (nArgs == 0 && strings.Contains(tmpl, "%%")) {
			line := strings.Count(src[:site.Offset], "\n") + 1
			out = append(out, fmt.Sprintf("%s:%d skeinTr(%s) passed %d arg(s) after key but template %q requires %d", relPath, line, key, nArgs, tmpl, req))
		}
	}
	for _, site := range findSwiftCalls(src, "key") {
		if len(site.Args) < 1 {
			continue
		}
		key, ok := resolveSkeinKeyExpr(site.Args[0], sym2key, catalog)
		if !ok {
			continue
		}
		nArgs, known := countDotKeyArrayArgs(site.Args)
		if !known {
			continue
		}
		tmpl := catalog[key]
		req := requiredTemplateArgs(tmpl)
		if nArgs < req {
			line := strings.Count(src[:site.Offset], "\n") + 1
			out = append(out, fmt.Sprintf("%s:%d .key(%s, ...) passed %d arg(s) but template %q requires %d", relPath, line, key, nArgs, tmpl, req))
		}
	}
	sort.Strings(out)
	return out
}

func loadSkeinStringsGenSymbols(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, m := range skeinStrConstRe.FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = m[2]
	}
	return out, nil
}

func TestI18nSwiftCallParserAndPlaceholderRules(t *testing.T) {
	catalog := map[string]string{
		"plain_label":  "Save",
		"percent_done": "Battery: 100%%",
		"one_pos":      "Hi %1$s",
		"two_pos":      "%1$s has %2$d items",
		"repeated_pos": "%1$s / %1$s",
		"seq_two":      "%s copied %d bytes",
		"curly_two":    "{0} -> {1}",
		"mixed_one":    "%1$s and %s",
	}
	sym2key := map[string]string{
		"plain_label":  "plain_label",
		"percent_done": "percent_done",
		"one_pos":      "one_pos",
		"two_pos":      "two_pos",
		"repeated_pos": "repeated_pos",
		"seq_two":      "seq_two",
		"curly_two":    "curly_two",
		"mixed_one":    "mixed_one",
	}

	t.Run("requiredTemplateArgs", func(t *testing.T) {
		cases := map[string]int{
			"Save":                0,
			"Battery: 100%%":      0,
			"Hi %1$s":             1,
			"%1$s has %2$d items": 2,
			"%3$s and %1$s":       3,
			"%1$s / %1$s":         1,
			"%s copied %d bytes":  2,
			"{0} -> {1}":          2,
			"{2} only":            3,
			"%1$s and %s":         1,
			"100% sure":           0,
		}
		for tmpl, want := range cases {
			if got := requiredTemplateArgs(tmpl); got != want {
				t.Errorf("requiredTemplateArgs(%q) = %d, want %d", tmpl, got, want)
			}
		}
	})

	t.Run("balanced extraction and filtering", func(t *testing.T) {
		src := `
// skeinTr(locale, SkeinStr.one_pos) inside comment
/* outer /* skeinTr(locale, SkeinStr.two_pos) */ still comment */
let decoy = "string with skeinTr(locale, SkeinStr.one_pos) and \" quotes, ( ["
public func skeinTr(_ locale: String, _ key: String, _ args: CustomStringConvertible...) -> String { "" }

// Valid calls (must not report)
_ = skeinTr(locale, SkeinStr.plain_label)
_ = skeinTr(locale, SkeinStr.percent_done, "%")
_ = skeinTr(locale, SkeinStr.two_pos, "name, with (parens)", compute(a, [1, 2]))
_ = skeinTr(locale, SkeinStr.seq_two, "a\(user("x,y"))b", 42)
_ = skeinTr(locale, SkeinStr.repeated_pos, 7)
_ = skeinTr(locale, "curly_two", "x", "y")
_ = skeinTr(locale, SkeinStr.plain_label /* trailing comment, with comma */)
_ = ok ? UiMessageSpec.key(SkeinStr.one_pos, ["a"]) : .key(SkeinStr.two_pos, ["a", b(1, 2)])

// Non-literal / dynamic keys must be skipped without false positives
_ = skeinTr(locale, cond ? SkeinStr.one_pos : SkeinStr.plain_label)
_ = skeinTr(locale, dynamicKey)
_ = ui.key(dynamicKey)
caseLabel(.key(let k, let v))

// Violations (must report exactly 7)
_ = skeinTr(locale, SkeinStr.one_pos)
_ = skeinTr(locale, SkeinStr.two_pos, "only one")
_ = skeinTr(locale, SkeinStr.seq_two, "only one")
_ = skeinTr(locale, SkeinStr.curly_two, "only one")
_ = skeinTr(locale, SkeinStr.percent_done)
_ = .key(SkeinStr.two_pos, ["only one"])
_ = .key(SkeinStr.one_pos, [])
_ = Text("\(skeinTr(locale, SkeinStr.one_pos)) suffix (with parens, comma)")
_ = Text("\(skeinTr(locale, SkeinStr.one_pos, "ok")) fine")
`
		viol := findI18nPlaceholderViolationsInSource("Sample.swift", src, catalog, sym2key)
		if len(viol) != 8 {
			t.Fatalf("expected 8 violations, got %d:\n%s", len(viol), strings.Join(viol, "\n"))
		}
		joined := strings.Join(viol, "\n")
		wantCounts := map[string]int{
			"skeinTr(one_pos) passed 0 arg(s)":      2, // plain call + interpolation call
			"skeinTr(two_pos) passed 1 arg(s)":      1,
			"skeinTr(seq_two) passed 1 arg(s)":      1,
			"skeinTr(curly_two) passed 1 arg(s)":    1,
			"skeinTr(percent_done) passed 0 arg(s)": 1,
			".key(two_pos, ...) passed 1 arg(s)":    1,
			".key(one_pos, ...) passed 0 arg(s)":    1,
		}
		for wantSub, wantN := range wantCounts {
			if got := strings.Count(joined, wantSub); got != wantN {
				t.Errorf("expected %d occurrence(s) of %q, got %d in violations:\n%s", wantN, wantSub, got, joined)
			}
		}

		// Verify nested call arguments and array element counts explicitly.
		trCalls := findSwiftCalls(src, "skeinTr")
		var foundTwoPos bool
		for _, c := range trCalls {
			if len(c.Args) >= 2 && c.Args[1] == "SkeinStr.two_pos" && len(c.Args) == 4 {
				foundTwoPos = true
			}
		}
		if !foundTwoPos {
			t.Errorf("failed to parse nested 4-arg skeinTr call with string commas and array args: %+v", trCalls)
		}
		keyCalls := findSwiftCalls(src, "key")
		var checkedThree bool
		threeSrc := `_ = .key(SkeinStr.curly_two, ["a,b", f(1, 2), [3, 4]])`
		for _, c := range findSwiftCalls(threeSrc, "key") {
			n, known := countDotKeyArrayArgs(c.Args)
			if known && n == 3 {
				checkedThree = true
			}
		}
		if !checkedThree || len(keyCalls) == 0 {
			t.Errorf("array literal element counting failed (checkedThree=%v)", checkedThree)
		}
	})
}

func TestI18nSwiftPlaceholderArgumentGate(t *testing.T) {
	root := locateTestRepoRoot(t)
	catalog, err := loadLocaleJSONMap(filepath.Join(root, "locales", "mobile", "en-US.json"))
	if err != nil {
		t.Fatalf("load mobile en-US catalog: %v", err)
	}
	sym2key, err := loadSkeinStringsGenSymbols(filepath.Join(root, "apps", "mobile", "iosApp", "SkeinApp", "Generated", "SkeinStringsGen.swift"))
	if err != nil {
		t.Fatalf("load SkeinStringsGen.swift symbols: %v", err)
	}
	if len(sym2key) == 0 || len(catalog) == 0 {
		t.Fatalf("empty i18n catalog (%d keys) or SkeinStr symbols (%d)", len(catalog), len(sym2key))
	}

	swiftRoot := filepath.Join(root, "apps", "mobile", "iosApp", "SkeinApp")
	var violations []string
	err = filepath.WalkDir(swiftRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "Generated" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".swift") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		violations = append(violations, findI18nPlaceholderViolationsInSource(filepath.ToSlash(rel), string(raw), catalog, sym2key)...)
		return nil
	})
	if err != nil {
		t.Fatalf("walk iOS Swift sources: %v", err)
	}
	sort.Strings(violations)
	if len(violations) > 0 {
		t.Errorf("iOS skeinTr / .key placeholder argument gate failed: %d violation(s):\n%s", len(violations), strings.Join(violations, "\n"))
	}
}
