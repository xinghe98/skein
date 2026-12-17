package protocol

import (
	"encoding/json"
	"testing"
)

func TestProjectBrowseDirsRoundTrip(t *testing.T) {
	if MethodProjectBrowseDirs != "project.browse_dirs" {
		t.Fatalf("unexpected MethodProjectBrowseDirs: %q", MethodProjectBrowseDirs)
	}
	res := BrowseProjectDirsResult{
		Path:       `/srv/projects`,
		ParentPath: `/srv`,
		PathSep:    `/`,
		HomePath:   `/home/alice`,
		Roots: []ProjectBrowseRoot{
			{Label: "Home", Path: `/home/alice`, Kind: ProjectBrowseRootHome},
			{Label: "/", Path: `/`, Kind: ProjectBrowseRootSystem},
		},
		Entries: []ProjectDirEntry{
			{Name: "skein", Path: `/srv/projects/skein`, IsGit: true},
			{Name: ".cache", Path: `/srv/projects/.cache`, IsHidden: true},
		},
		Truncated: true,
	}
	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("marshal BrowseProjectDirsResult: %v", err)
	}
	var decoded BrowseProjectDirsResult
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal BrowseProjectDirsResult: %v", err)
	}
	if decoded.Path != res.Path || decoded.ParentPath != res.ParentPath || decoded.PathSep != res.PathSep || !decoded.Truncated {
		t.Fatalf("round-trip mismatch: got %+v, want %+v", decoded, res)
	}
	if len(decoded.Roots) != 2 || decoded.Roots[0].Kind != ProjectBrowseRootHome {
		t.Fatalf("unexpected roots: %+v", decoded.Roots)
	}
	if len(decoded.Entries) != 2 || !decoded.Entries[0].IsGit || !decoded.Entries[1].IsHidden {
		t.Fatalf("unexpected entries: %+v", decoded.Entries)
	}
}
