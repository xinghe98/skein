//go:build !windows

package worktree

import "os/exec"

func configureGitCmd(_ *exec.Cmd) {}
