//go:build linux

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/xinghe98/skein/pkg/protocol"
)

type linuxPTYSession struct {
	id     string
	cwd    string
	master *os.File
	cmd    *exec.Cmd

	mu        sync.Mutex
	closed    bool
	doneCh    chan struct{}
	exitCode  int
	waitErr   error
	closeOnce sync.Once
}

func openPlatformPTY(id string, params protocol.PTYOpenParams) (Session, error) {
	bin, args := resolveLinuxCommand(params.Command, params.Args)

	masterFD, err := unix.Open("/dev/ptmx", unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("pty: open /dev/ptmx: %w", err)
	}

	if err := unix.IoctlSetPointerInt(masterFD, unix.TIOCSPTLCK, 0); err != nil {
		_ = unix.Close(masterFD)
		return nil, fmt.Errorf("pty: TIOCSPTLCK: %w", err)
	}

	ptyNum, err := unix.IoctlGetUint32(masterFD, unix.TIOCGPTN)
	if err != nil {
		_ = unix.Close(masterFD)
		return nil, fmt.Errorf("pty: TIOCGPTN: %w", err)
	}

	slavePath := fmt.Sprintf("/dev/pts/%d", ptyNum)
	slaveFD, err := unix.Open(slavePath, unix.O_RDWR|unix.O_NOCTTY|unix.O_CLOEXEC, 0)
	if err != nil {
		_ = unix.Close(masterFD)
		return nil, fmt.Errorf("pty: open %s: %w", slavePath, err)
	}

	_ = unix.IoctlSetWinsize(masterFD, unix.TIOCSWINSZ, &unix.Winsize{
		Row: params.Rows,
		Col: params.Cols,
	})

	master := os.NewFile(uintptr(masterFD), "/dev/ptmx")
	slave := os.NewFile(uintptr(slaveFD), slavePath)

	cmd := exec.Command(bin, args...)
	cmd.Dir = params.Cwd
	cmd.Env = buildPTYEnv(params.Env)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}

	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		return nil, fmt.Errorf("pty: start %q: %w", bin, err)
	}
	// Parent must close slave fd immediately so EOF/EIO triggers when child exits.
	_ = slave.Close()

	sess := &linuxPTYSession{
		id:     id,
		cwd:    params.Cwd,
		master: master,
		cmd:    cmd,
		doneCh: make(chan struct{}),
	}

	go sess.waitLoop()
	return sess, nil
}

func (s *linuxPTYSession) waitLoop() {
	err := s.cmd.Wait()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			s.exitCode = exitErr.ExitCode()
		} else {
			s.exitCode = 1
			s.waitErr = err
		}
	} else {
		s.exitCode = 0
	}
	close(s.doneCh)
}

func (s *linuxPTYSession) ID() string  { return s.id }
func (s *linuxPTYSession) Cwd() string { return s.cwd }

func (s *linuxPTYSession) Read(p []byte) (int, error) {
	n, err := s.master.Read(p)
	// On Linux, reading the PTY master after all slave fds close returns EIO.
	if err != nil && (errors.Is(err, syscall.EIO) || errors.Is(err, os.ErrClosed)) {
		return n, io.EOF
	}
	return n, err
}

func (s *linuxPTYSession) Write(p []byte) (int, error) {
	return s.master.Write(p)
}

func (s *linuxPTYSession) Resize(cols, rows uint16) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return io.ErrClosedPipe
	}
	rawConn, err := s.master.SyscallConn()
	s.mu.Unlock()
	if err != nil {
		return err
	}

	var ioctlErr error
	if ctrlErr := rawConn.Control(func(fd uintptr) {
		ioctlErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{
			Row: rows,
			Col: cols,
		})
	}); ctrlErr != nil {
		return ctrlErr
	}
	return ioctlErr
}

func (s *linuxPTYSession) Done() <-chan struct{} {
	return s.doneCh
}

func (s *linuxPTYSession) Wait() (int, error) {
	<-s.doneCh
	return s.exitCode, s.waitErr
}

func (s *linuxPTYSession) Close() error {
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.mu.Unlock()

		if s.cmd != nil && s.cmd.Process != nil {
			pid := s.cmd.Process.Pid
			_ = syscall.Kill(-pid, syscall.SIGHUP)
			_ = syscall.Kill(-pid, syscall.SIGTERM)
		}
		_ = s.master.Close()

		select {
		case <-s.doneCh:
		case <-time.After(1500 * time.Millisecond):
			if s.cmd != nil && s.cmd.Process != nil {
				_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
				_ = s.cmd.Process.Kill()
			}
			select {
			case <-s.doneCh:
			case <-time.After(500 * time.Millisecond):
			}
		}
	})
	return nil
}

func resolveLinuxCommand(command string, args []string) (string, []string) {
	trimmed := strings.TrimSpace(command)
	if trimmed != "" {
		return trimmed, args
	}
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if _, err := os.Stat(sh); err == nil {
			return sh, nil
		}
	}
	for _, cand := range []string{"/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand, nil
		}
	}
	return "/bin/sh", nil
}
