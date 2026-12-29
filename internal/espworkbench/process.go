package espworkbench

import (
	"errors"
	"os/exec"
	"sync"
	"time"
)

// Reported as the operation's error when the user stopped it.
var ErrCancelled = errors.New("cancelled")

// How long a cancelled tool gets to clean up before it is killed.
const cancelGrace = 5 * time.Second

// A started tool together with everything it spawned: idf.py runs cmake,
// ninja and compilers, and stopping only idf.py would leave those running.
type process struct {
	cmd      *exec.Cmd
	finished chan struct{}

	mu        sync.Mutex
	cancelled bool
}

// The operation in progress. The UI only ever runs one at a time.
var (
	currentMu sync.Mutex
	current   *process
)

func startProcess(cmd *exec.Cmd) (*process, error) {
	setProcessGroup(cmd)
	currentMu.Lock()
	defer currentMu.Unlock()
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	current = &process{cmd: cmd, finished: make(chan struct{})}
	return current, nil
}

// Waits for the tool to exit. Returns ErrCancelled if it was stopped, or nil
// if it managed to finish successfully anyway.
func (p *process) wait() error {
	err := p.cmd.Wait()

	currentMu.Lock()
	if current == p {
		current = nil
	}
	currentMu.Unlock()
	close(p.finished)

	p.mu.Lock()
	defer p.mu.Unlock()
	if err != nil && p.cancelled {
		return ErrCancelled
	}
	return err
}

// Asks the running operation to stop, and kills it if it hasn't within
// cancelGrace. Returns false when no tool is running (yet).
func CancelOperation() bool {
	currentMu.Lock()
	p := current
	currentMu.Unlock()
	if p == nil {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancelled {
		return true
	}
	p.cancelled = true
	interruptGroup(p.cmd)
	go func() {
		select {
		case <-p.finished:
		case <-time.After(cancelGrace):
			killGroup(p.cmd)
		}
	}()
	return true
}

// Stops the running operation, if any, and waits until it is gone. Used on
// exit so nothing keeps building or flashing in the background.
func StopOperation() {
	currentMu.Lock()
	p := current
	currentMu.Unlock()
	if p == nil {
		return
	}
	CancelOperation()
	select {
	case <-p.finished:
	case <-time.After(cancelGrace + time.Second):
	}
}
