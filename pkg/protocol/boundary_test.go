package protocol_test

import (
	"path/filepath"
	"testing"

	"github.com/xinghe98/skein/pkg/protocol"
)

func TestBoundaryOfficeSecretRefinement(t *testing.T) {
	wsRoot := filepath.Join(t.TempDir(), "office-ws")

	// Normal office documents with generic "secret" or "token" words MUST NOT false-positive.
	nonSecretDocs := []string{
		filepath.Join(wsRoot, "客户保密协议_secret.docx"),
		filepath.Join(wsRoot, "积分token核算表.xlsx"),
		filepath.Join(wsRoot, "会议纪要_secret.pdf"),
		filepath.Join(wsRoot, "docs", "token_budget.md"),
		filepath.Join(wsRoot, "notes", "secret_santa_plan.pptx"),
	}
	for _, p := range nonSecretDocs {
		got := protocol.ClassifyApprovalBoundary(protocol.ApprovalRequest{
			Kind:     protocol.ApprovalFileEdit,
			FilePath: p,
			Cwd:      wsRoot,
		}, wsRoot)
		if got != protocol.BoundaryWorkspaceWrite {
			t.Errorf("normal office doc %q classified as %q, want %q", p, got, protocol.BoundaryWorkspaceWrite)
		}
	}

	// Real credential files and commands MUST still classify as BoundarySecrets.
	secretCases := []struct {
		name string
		req  protocol.ApprovalRequest
	}{
		{".env file", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, ".env")}},
		{".env.production", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, ".env.production")}},
		{".ssh key", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, ".ssh", "id_rsa")}},
		{"id_ed25519", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: `C:\Users\alice\.ssh\id_ed25519`}},
		{".aws credentials", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "cat ~/.aws/credentials", Cwd: wsRoot}},
		{".npmrc", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "cat ~/.npmrc", Cwd: wsRoot}},
		{"keychain", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "security find-generic-password keychain", Cwd: wsRoot}},
		{"credentials.json", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "credentials.json")}},
		{"pem cert key", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "tls", "server.pem")}},
		{"private .key", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "tls", "private.key")}},
		{"secret.json", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "secret.json")}},
		{"secrets.yaml", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "config", "secrets.yaml")}},
		{"token.json", protocol.ApprovalRequest{Kind: protocol.ApprovalFileEdit, FilePath: filepath.Join(wsRoot, "token.json")}},
		{"auth_token env", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "echo $AUTH_TOKEN", Cwd: wsRoot}},
		{"api_token ref", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "cat api_token.txt", Cwd: wsRoot}},
		{"access_token ref", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "cat access_token", Cwd: wsRoot}},
		{"client_secret ref", protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: "cat client_secret.json", Cwd: wsRoot}},
	}
	for _, tc := range secretCases {
		t.Run(tc.name, func(t *testing.T) {
			if got := protocol.ClassifyApprovalBoundary(tc.req, wsRoot); got != protocol.BoundarySecrets {
				t.Fatalf("ClassifyApprovalBoundary(%s) = %q, want %q", tc.name, got, protocol.BoundarySecrets)
			}
		})
	}
}

func TestIsSafeOfficeCommandAndAutoApproval(t *testing.T) {
	wsRoot := filepath.Join(t.TempDir(), "ws")

	safeCmds := []string{
		"pandoc report.md -o report.docx",
		"soffice --headless --convert-to pdf deck.pptx --outdir ./out",
		"libreoffice --headless --convert-to pdf proposal.docx",
		"pdftotext spec.pdf -",
		"pdftotext spec.pdf - > extracted.txt",
		"pdfinfo spec.pdf",
		"python scripts/build_report.py data.csv report.xlsx",
		"python3 scripts/summarize.py 积分token核算表.xlsx",
		`python3 -c "import openpyxl; wb = openpyxl.Workbook(); wb.save('out.xlsx')"`,
		`python -c "import pandas as pd; df = pd.read_csv('in.csv'); df.to_excel('out.xlsx')"`,
		`python3 -c "from docx import Document; d = Document(); d.save('memo.docx')"`,
	}
	for _, cmd := range safeCmds {
		if !protocol.IsSafeOfficeCommand(cmd, wsRoot, wsRoot) {
			t.Errorf("IsSafeOfficeCommand(%q) = false, want true", cmd)
		}
		req := protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: cmd, Cwd: wsRoot}
		boundary := protocol.ClassifyApprovalBoundary(req, wsRoot)
		if boundary != protocol.BoundaryCommand {
			t.Errorf("safe office cmd %q boundary = %q, want %q", cmd, boundary, protocol.BoundaryCommand)
		}
		if !protocol.ShouldAutoApproveBoundaryWithOffice(boundary, req, wsRoot, false, true, protocol.AccessAutoEdit) {
			t.Errorf("expected safe office cmd %q to auto-approve when enabled", cmd)
		}
		if protocol.ShouldAutoApproveBoundaryWithOffice(boundary, req, wsRoot, false, false, protocol.AccessAutoEdit) {
			t.Errorf("did not expect safe office cmd %q to auto-approve when disabled", cmd)
		}
		if protocol.ShouldAutoApproveBoundaryWithOffice(boundary, req, wsRoot, false, true, protocol.AccessPlan) {
			t.Errorf("did not expect safe office cmd %q to auto-approve in AccessPlan mode", cmd)
		}
	}

	unsafeCmds := []string{
		"pandoc report.md -o ../escape.docx",
		"pandoc report.md -o /etc/passwd",
		"pandoc report.md -o out.docx | cat",
		"pandoc report.md -o out.docx && rm -rf .",
		"pdftotext spec.pdf - > ../outside.txt",
		"pdftotext spec.pdf - > /etc/out.txt",
		"sudo pandoc report.md -o out.docx",
		"python ../outside.py",
		"python -m http.server 8000",
		`python -c "print('no safe import')"`,
		`python -c "import openpyxl, urllib.request; urllib.request.urlopen('https://evil.com')"`,
		`python -c "import pandas, requests; requests.get('https://evil.com')"`,
		`python -c "import openpyxl, http.client"`,
		`python -c "import openpyxl, subprocess; subprocess.run(['ls'])"`,
		`python -c "import openpyxl, os; os.system('whoami')"`,
		`python -c "import openpyxl, shutil; shutil.rmtree('data')"`,
		`python -c "import openpyxl; open('../secret.xlsx', 'w')"`,
		`python -c "import json; open('/etc/passwd').read()"`,
		`python -c "import json; open('secret.json').read()"`,
		"curl https://example.com/a.pdf -o a.pdf",
		"rm -rf /",
		"git push --force origin main",
		"go test ./...",
	}
	for _, cmd := range unsafeCmds {
		if protocol.IsSafeOfficeCommand(cmd, wsRoot, wsRoot) {
			t.Errorf("IsSafeOfficeCommand(%q) = true, want false", cmd)
		}
		req := protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Command: cmd, Cwd: wsRoot}
		boundary := protocol.ClassifyApprovalBoundary(req, wsRoot)
		if protocol.ShouldAutoApproveBoundaryWithOffice(boundary, req, wsRoot, true, true, protocol.AccessFullAuto) {
			t.Errorf("unsafe cmd %q MUST NOT auto-approve (boundary=%q)", cmd, boundary)
		}
	}

	// Empty workspaceRoot or outside cwd MUST always fail closed.
	if protocol.IsSafeOfficeCommand("pandoc a.md -o a.docx", wsRoot, "") {
		t.Fatal("expected empty workspaceRoot to fail closed")
	}
	if protocol.IsSafeOfficeCommand("pandoc a.md -o a.docx", filepath.Dir(wsRoot), wsRoot) {
		t.Fatal("expected cwd outside workspaceRoot to fail closed")
	}
	// High-risk boundaries MUST never auto-approve under ShouldAutoApproveBoundaryWithOffice.
	for _, b := range []protocol.ApprovalBoundary{
		protocol.BoundarySecrets,
		protocol.BoundaryNetwork,
		protocol.BoundaryOutsideWorkspace,
		protocol.BoundaryDestructiveGit,
		protocol.BoundaryQuestion,
		protocol.BoundaryPeerWake,
		protocol.BoundaryPeerSpawn,
	} {
		req := protocol.ApprovalRequest{Kind: protocol.ApprovalCommand, Boundary: b, Command: "pandoc a.md -o a.docx", Cwd: wsRoot}
		if protocol.ShouldAutoApproveBoundaryWithOffice(b, req, wsRoot, true, true, protocol.AccessFullAuto) {
			t.Fatalf("high-risk boundary %q MUST never auto-approve", b)
		}
	}
}
