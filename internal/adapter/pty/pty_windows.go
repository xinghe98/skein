//go:build windows

package pty

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/xinghe98/skein/pkg/protocol"
)

var (
	modkernel32                           = windows.NewLazySystemDLL("kernel32.dll")
	procInitializeProcThreadAttributeList = modkernel32.NewProc("InitializeProcThreadAttributeList")
	procUpdateProcThreadAttribute         = modkernel32.NewProc("UpdateProcThreadAttribute")
	procDeleteProcThreadAttributeList     = modkernel32.NewProc("DeleteProcThreadAttributeList")
)

type windowsPTYSession struct {
	id  string
	cwd string

	hpcMu sync.Mutex
	hpc   windows.Handle

	procMu     sync.Mutex
	procHandle windows.Handle
	jobHandle  windows.Handle

	inFile  *os.File
	outFile *os.File

	closingCh chan struct{}
	doneCh    chan struct{}
	exitCode  int
	waitErr   error
	closeOnce sync.Once
}

func openPlatformPTY(id string, params protocol.PTYOpenParams) (Session, error) {
	argv, err := resolveWindowsCommand(params.Command, params.Args)
	if err != nil {
		return nil, err
	}

	var ptyInRead, ptyInWrite windows.Handle
	if err := windows.CreatePipe(&ptyInRead, &ptyInWrite, nil, 0); err != nil {
		return nil, fmt.Errorf("pty: CreatePipe(in): %w", err)
	}
	var ptyOutRead, ptyOutWrite windows.Handle
	if err := windows.CreatePipe(&ptyOutRead, &ptyOutWrite, nil, 0); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		return nil, fmt.Errorf("pty: CreatePipe(out): %w", err)
	}

	size := windows.Coord{
		X: int16(params.Cols),
		Y: int16(params.Rows),
	}
	var hpc windows.Handle
	if err := windows.CreatePseudoConsole(size, ptyInRead, ptyOutWrite, 0, &hpc); err != nil {
		_ = windows.CloseHandle(ptyInRead)
		_ = windows.CloseHandle(ptyInWrite)
		_ = windows.CloseHandle(ptyOutRead)
		_ = windows.CloseHandle(ptyOutWrite)
		return nil, fmt.Errorf("pty: CreatePseudoConsole: %w", err)
	}
	// Close the child-facing pipe ends now duplicated inside conhost.exe so EOF propagates cleanly.
	_ = windows.CloseHandle(ptyInRead)
	_ = windows.CloseHandle(ptyOutWrite)

	inFile := os.NewFile(uintptr(ptyInWrite), "conpty-stdin-"+id)
	outFile := os.NewFile(uintptr(ptyOutRead), "conpty-stdout-"+id)

	cleanupEarly := func() {
		windows.ClosePseudoConsole(hpc)
		_ = inFile.Close()
		_ = outFile.Close()
	}

	var attrSize uintptr
	_, _, _ = procInitializeProcThreadAttributeList.Call(0, 1, 0, uintptr(unsafe.Pointer(&attrSize)))
	if attrSize == 0 {
		cleanupEarly()
		return nil, errors.New("pty: InitializeProcThreadAttributeList returned zero size")
	}

	attrBuf := make([]byte, attrSize)
	r1, _, initErr := procInitializeProcThreadAttributeList.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		1,
		0,
		uintptr(unsafe.Pointer(&attrSize)),
	)
	if r1 == 0 {
		cleanupEarly()
		return nil, fmt.Errorf("pty: InitializeProcThreadAttributeList: %w", initErr)
	}
	defer func() {
		_, _, _ = procDeleteProcThreadAttributeList.Call(uintptr(unsafe.Pointer(&attrBuf[0])))
	}()

	// Note: For PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, Win32 expects the HPCON value
	// itself in lpValue (not &hpc). Passing uintptr(hpc) directly avoids storing a
	// non-Go handle inside a GC-scanned unsafe.Pointer field.
	r1, _, updErr := procUpdateProcThreadAttribute.Call(
		uintptr(unsafe.Pointer(&attrBuf[0])),
		0,
		windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE,
		uintptr(hpc),
		unsafe.Sizeof(hpc),
		0,
		0,
	)
	if r1 == 0 {
		cleanupEarly()
		return nil, fmt.Errorf("pty: UpdateProcThreadAttribute(PSEUDOCONSOLE): %w", updErr)
	}

	cmdLineStr := windows.ComposeCommandLine(argv)
	cmdLineUTF16, err := windows.UTF16PtrFromString(cmdLineStr)
	if err != nil {
		cleanupEarly()
		return nil, fmt.Errorf("pty: encode command line: %w", err)
	}

	cwdUTF16, err := windows.UTF16PtrFromString(params.Cwd)
	if err != nil {
		cleanupEarly()
		return nil, fmt.Errorf("pty: encode cwd: %w", err)
	}

	envBlock := buildUTF16EnvBlock(buildPTYEnv(params.Env))

	var siEx windows.StartupInfoEx
	siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
	// Explicitly set STARTF_USESTDHANDLES with zero handles so the child attaches
	// stdin/stdout/stderr to the PseudoConsole rather than inheriting redirected parent pipes.
	siEx.StartupInfo.Flags = windows.STARTF_USESTDHANDLES
	siEx.StartupInfo.StdInput = 0
	siEx.StartupInfo.StdOutput = 0
	siEx.StartupInfo.StdErr = 0
	siEx.ProcThreadAttributeList = (*windows.ProcThreadAttributeList)(unsafe.Pointer(&attrBuf[0]))

	var procInfo windows.ProcessInformation
	creationFlags := uint32(windows.EXTENDED_STARTUPINFO_PRESENT | windows.CREATE_UNICODE_ENVIRONMENT)
	err = windows.CreateProcess(
		nil,
		cmdLineUTF16,
		nil,
		nil,
		false,
		creationFlags,
		&envBlock[0],
		cwdUTF16,
		&siEx.StartupInfo,
		&procInfo,
	)
	runtime.KeepAlive(attrBuf)
	runtime.KeepAlive(envBlock)
	if err != nil {
		cleanupEarly()
		return nil, fmt.Errorf("pty: CreateProcess(%q): %w", argv[0], err)
	}
	_ = windows.CloseHandle(procInfo.Thread)

	jobHandle := attachKillOnCloseJob(procInfo.Process)

	sess := &windowsPTYSession{
		id:         id,
		cwd:        params.Cwd,
		hpc:        hpc,
		procHandle: procInfo.Process,
		jobHandle:  jobHandle,
		inFile:     inFile,
		outFile:    outFile,
		closingCh:  make(chan struct{}),
		doneCh:     make(chan struct{}),
	}

	go sess.waitLoop(procInfo.Process)
	return sess, nil
}

func (s *windowsPTYSession) waitLoop(proc windows.Handle) {
	_, _ = windows.WaitForSingleObject(proc, windows.INFINITE)

	s.procMu.Lock()
	if s.procHandle != 0 {
		var code uint32
		if err := windows.GetExitCodeProcess(s.procHandle, &code); err == nil {
			s.exitCode = int(code)
		} else {
			s.waitErr = err
		}
		_ = windows.CloseHandle(s.procHandle)
		s.procHandle = 0
	}
	s.procMu.Unlock()

	// Allow conhost.exe to flush trailing VT frames for short-lived commands
	// unless explicit Close() is already tearing down the session.
	select {
	case <-s.closingCh:
	case <-time.After(100 * time.Millisecond):
	}

	s.closeHPCON()
	s.releaseJob()
	close(s.doneCh)
}

func (s *windowsPTYSession) ID() string  { return s.id }
func (s *windowsPTYSession) Cwd() string { return s.cwd }

func (s *windowsPTYSession) Read(p []byte) (int, error) {
	n, err := s.outFile.Read(p)
	if err != nil && (errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, os.ErrClosed)) {
		return n, io.EOF
	}
	return n, err
}

func (s *windowsPTYSession) Write(p []byte) (int, error) {
	return s.inFile.Write(p)
}

func (s *windowsPTYSession) Resize(cols, rows uint16) error {
	s.hpcMu.Lock()
	defer s.hpcMu.Unlock()
	if s.hpc == 0 {
		return io.ErrClosedPipe
	}
	return windows.ResizePseudoConsole(s.hpc, windows.Coord{
		X: int16(cols),
		Y: int16(rows),
	})
}

func (s *windowsPTYSession) Done() <-chan struct{} {
	return s.doneCh
}

func (s *windowsPTYSession) Wait() (int, error) {
	<-s.doneCh
	return s.exitCode, s.waitErr
}

func (s *windowsPTYSession) Close() error {
	s.closeOnce.Do(func() {
		close(s.closingCh)
		_ = s.inFile.Close()
		// Tear down the PseudoConsole first so conhost detaches cleanly before
		// terminating the client process tree (prevents condrv.sys IRP stalls).
		s.closeHPCON()
		s.terminateProcessTree()

		select {
		case <-s.doneCh:
		case <-time.After(2 * time.Second):
			_ = s.outFile.Close()
			select {
			case <-s.doneCh:
			case <-time.After(3 * time.Second):
			}
		}

		_ = s.outFile.Close()
	})
	return nil
}

func (s *windowsPTYSession) closeHPCON() {
	s.hpcMu.Lock()
	h := s.hpc
	s.hpc = 0
	s.hpcMu.Unlock()
	if h != 0 {
		windows.ClosePseudoConsole(h)
	}
}

func (s *windowsPTYSession) terminateProcessTree() {
	s.procMu.Lock()
	job := s.jobHandle
	s.jobHandle = 0
	proc := s.procHandle
	s.procMu.Unlock()

	if job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
	if proc != 0 {
		_ = windows.TerminateProcess(proc, 1)
	}
}

func (s *windowsPTYSession) releaseJob() {
	s.procMu.Lock()
	job := s.jobHandle
	s.jobHandle = 0
	s.procMu.Unlock()
	if job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func attachKillOnCloseJob(proc windows.Handle) windows.Handle {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	)
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0
	}
	return job
}

func resolveWindowsCommand(command string, args []string) ([]string, error) {
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		for _, candidate := range []string{"pwsh.exe", "powershell.exe", "cmd.exe"} {
			if resolved, err := exec.LookPath(candidate); err == nil && resolved != "" {
				return []string{resolved}, nil
			}
		}
		if comspec := strings.TrimSpace(os.Getenv("COMSPEC")); comspec != "" {
			return []string{comspec}, nil
		}
		return []string{"cmd.exe"}, nil
	}

	resolved := trimmed
	if !filepath.IsAbs(resolved) {
		if lp, err := exec.LookPath(resolved); err == nil && lp != "" {
			resolved = lp
		}
	}

	ext := strings.ToLower(filepath.Ext(resolved))
	if ext == ".cmd" || ext == ".bat" {
		comspec := strings.TrimSpace(os.Getenv("COMSPEC"))
		if comspec == "" {
			if lp, err := exec.LookPath("cmd.exe"); err == nil && lp != "" {
				comspec = lp
			} else {
				comspec = "cmd.exe"
			}
		}
		argv := make([]string, 0, len(args)+3)
		argv = append(argv, comspec, "/c", resolved)
		argv = append(argv, args...)
		return argv, nil
	}

	argv := make([]string, 0, len(args)+1)
	argv = append(argv, resolved)
	argv = append(argv, args...)
	return argv, nil
}

func buildUTF16EnvBlock(env []string) []uint16 {
	if len(env) == 0 {
		return []uint16{0, 0}
	}
	var block []uint16
	for _, entry := range env {
		if strings.IndexByte(entry, 0) >= 0 {
			continue
		}
		encoded := utf16.Encode([]rune(entry))
		block = append(block, encoded...)
		block = append(block, 0)
	}
	block = append(block, 0)
	if len(block) < 2 {
		return []uint16{0, 0}
	}
	return block
}
