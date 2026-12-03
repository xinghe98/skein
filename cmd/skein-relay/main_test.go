package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSkeinRelayZeroMyGoDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/cmd/skein-relay")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "github.com/egoist/mygo") {
			t.Fatalf("architecture boundary violation: cmd/skein-relay must not depend on mygo, found %q", pkg)
		}
	}
}
