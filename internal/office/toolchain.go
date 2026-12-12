package office

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/xinghe98/skein/pkg/protocol"
)

const (
	pythonProbeTimeout = 4 * time.Second
	cliProbeTimeout    = 2 * time.Second
)

const pythonOfficeProbeScript = `import sys, json, importlib.util
try:
    import importlib.metadata as md
except Exception:
    md = None
mods = [
    ("openpyxl", "openpyxl"),
    ("pandas", "pandas"),
    ("python-docx", "docx"),
    ("python-pptx", "pptx"),
    ("reportlab", "reportlab"),
    ("weasyprint", "weasyprint"),
]
pkgs = {}
for name, mod in mods:
    spec = None
    try:
        spec = importlib.util.find_spec(mod)
    except Exception:
        spec = None
    ver = ""
    if spec is not None and md is not None:
        try:
            ver = md.version(name)
        except Exception:
            ver = ""
    pkgs[name] = {"available": spec is not None, "version": ver}
print(json.dumps({"version": sys.version.split()[0], "packages": pkgs}))`

type pythonProbePayload struct {
	Version  string `json:"version"`
	Packages map[string]struct {
		Available bool   `json:"available"`
		Version   string `json:"version"`
	} `json:"packages"`
}

// ProbeOfficeToolchain inspects the host for Python, key office/document Python packages
// (openpyxl, pandas, python-docx, python-pptx, reportlab, weasyprint) via a single fast
// one-liner (4s timeout), plus external converters (pandoc, LibreOffice/soffice, node).
func ProbeOfficeToolchain(ctx context.Context) protocol.OfficeToolchainReport {
	if ctx == nil {
		ctx = context.Background()
	}
	report := protocol.OfficeToolchainReport{
		CheckedAt: time.Now().UTC(),
	}

	var pyRes *pythonProbePayload
	seenBins := make(map[string]bool)
	for _, candidate := range []string{"python3", "python"} {
		pyBin, err := exec.LookPath(candidate)
		if err != nil || strings.TrimSpace(pyBin) == "" || seenBins[pyBin] {
			continue
		}
		seenBins[pyBin] = true
		if payload, ok := runPythonOfficeProbe(ctx, pyBin); ok {
			report.PythonAvailable = true
			report.PythonBinary = pyBin
			report.PythonVersion = payload.Version
			pyRes = &payload
			break
		}
	}

	pyPackages := []struct {
		name string
		hint string
	}{
		{"openpyxl", "pip install openpyxl"},
		{"pandas", "pip install pandas"},
		{"python-docx", "pip install python-docx"},
		{"python-pptx", "pip install python-pptx"},
		{"reportlab", "pip install reportlab"},
		{"weasyprint", "pip install weasyprint"},
	}

	tools := make([]protocol.OfficeToolStatus, 0, len(pyPackages)+3)
	for _, pkg := range pyPackages {
		st := protocol.OfficeToolStatus{
			Name:        pkg.name,
			Kind:        "python_package",
			BinaryPath:  report.PythonBinary,
			InstallHint: pkg.hint,
		}
		if pyRes != nil {
			if info, ok := pyRes.Packages[pkg.name]; ok && info.Available {
				st.Available = true
				st.Version = info.Version
			}
		}
		tools = append(tools, st)
	}

	tools = append(tools,
		probeCLITool(ctx, "pandoc", []string{"pandoc"}, []string{"--version"}, installHintFor("pandoc")),
		probeCLITool(ctx, "libreoffice", []string{"soffice", "libreoffice"}, []string{"--version"}, installHintFor("libreoffice")),
		probeCLITool(ctx, "node", []string{"node"}, []string{"--version"}, installHintFor("node")),
	)

	report.Tools = tools
	return report
}

func findFirstBinary(candidates ...string) string {
	for _, name := range candidates {
		if p, err := exec.LookPath(name); err == nil && strings.TrimSpace(p) != "" {
			return p
		}
	}
	return ""
}

func runPythonOfficeProbe(ctx context.Context, pyBin string) (pythonProbePayload, bool) {
	probeCtx, cancel := context.WithTimeout(ctx, pythonProbeTimeout)
	defer cancel()

	cmd := exec.CommandContext(probeCtx, pyBin, "-c", pythonOfficeProbeScript)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		return pythonProbePayload{}, false
	}

	var payload pythonProbePayload
	if err := json.Unmarshal(bytes.TrimSpace(stdout.Bytes()), &payload); err != nil {
		return pythonProbePayload{}, false
	}
	return payload, true
}

func probeCLITool(ctx context.Context, displayName string, binaries []string, versionArgs []string, hint string) protocol.OfficeToolStatus {
	st := protocol.OfficeToolStatus{
		Name:        displayName,
		Kind:        "cli",
		InstallHint: hint,
	}
	bin := findFirstBinary(binaries...)
	if bin == "" {
		return st
	}
	st.Available = true
	st.BinaryPath = bin

	probeCtx, cancel := context.WithTimeout(ctx, cliProbeTimeout)
	defer cancel()
	cmd := exec.CommandContext(probeCtx, bin, versionArgs...)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err == nil {
		firstLine := strings.TrimSpace(strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n")[0])
		st.Version = firstLine
	}
	return st
}

func installHintFor(tool string) string {
	switch tool {
	case "pandoc":
		switch runtime.GOOS {
		case "windows":
			return "winget install --id JohnMacFarlane.Pandoc"
		case "darwin":
			return "brew install pandoc"
		default:
			return "sudo apt install pandoc"
		}
	case "libreoffice":
		switch runtime.GOOS {
		case "windows":
			return "winget install --id TheDocumentFoundation.LibreOffice"
		case "darwin":
			return "brew install --cask libreoffice"
		default:
			return "sudo apt install libreoffice"
		}
	case "node":
		switch runtime.GOOS {
		case "windows":
			return "winget install --id OpenJS.NodeJS.LTS"
		case "darwin":
			return "brew install node"
		default:
			return "https://nodejs.org/"
		}
	default:
		return ""
	}
}
