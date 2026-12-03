package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestSkeindZeroMyGoDependency(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "github.com/xinghe98/skein/cmd/skeind")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps failed: %v\n%s", err, string(out))
	}
	for _, pkg := range strings.Split(string(out), "\n") {
		pkg = strings.TrimSpace(pkg)
		if strings.Contains(pkg, "github.com/egoist/mygo") {
			t.Fatalf("architecture boundary violation: cmd/skeind must not depend on mygo, found %q", pkg)
		}
	}
}
