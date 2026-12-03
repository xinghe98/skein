package plugin

import (
	"bytes"
	"runtime"
	"sync"
)

// reentrantMutex is a pure-Go mutex keyed by the active goroutine ID parsed from
// runtime.Stack so synchronous Lua -> Go -> Engine.EmitHook -> Lua callbacks
// on the same goroutine re-enter safely without deadlocking, while concurrent
// goroutines remain strictly mutually excluded.
type reentrantMutex struct {
	mu    sync.Mutex
	cond  *sync.Cond
	owner uint64
	depth int
}

func newReentrantMutex() *reentrantMutex {
	m := &reentrantMutex{}
	m.cond = sync.NewCond(&m.mu)
	return m
}

func (m *reentrantMutex) ensureCond() *sync.Cond {
	if m.cond == nil {
		m.cond = sync.NewCond(&m.mu)
	}
	return m.cond
}

// Lock acquires the mutex, allowing re-entrant acquisition on the owning goroutine.
func (m *reentrantMutex) Lock() {
	gid := currentGoroutineID()
	m.mu.Lock()
	if m.depth > 0 && m.owner == gid {
		m.depth++
		m.mu.Unlock()
		return
	}
	cond := m.ensureCond()
	for m.depth > 0 {
		cond.Wait()
	}
	m.owner = gid
	m.depth = 1
	m.mu.Unlock()
}

// Unlock releases one re-entrant acquisition of the mutex.
func (m *reentrantMutex) Unlock() {
	gid := currentGoroutineID()
	m.mu.Lock()
	if m.depth <= 0 || m.owner != gid {
		m.mu.Unlock()
		panic("plugin: unlock of reentrantMutex not owned by current goroutine")
	}
	m.depth--
	if m.depth == 0 {
		m.owner = 0
		m.ensureCond().Signal()
	}
	m.mu.Unlock()
}

func currentGoroutineID() uint64 {
	var buf [64]byte
	n := runtime.Stack(buf[:], false)
	b := buf[:n]
	prefix := []byte("goroutine ")
	if !bytes.HasPrefix(b, prefix) {
		return 0
	}
	b = b[len(prefix):]
	var id uint64
	for _, c := range b {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}
