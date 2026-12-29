//go:build !windows

package espworkbench

import (
	"errors"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestCancelStopsWholeProcessTree(t *testing.T) {
	logs := make(chan LogLine, 16)
	result := make(chan OperationDoneMsg, 1)
	go func() {
		result <- runStreaming(exec.Command("sh", "-c", "sleep 60 & echo $!; wait"), "tool", "ok", logs)
	}()
	child, err := strconv.Atoi(strings.TrimSpace((<-logs).Text))
	if err != nil {
		t.Fatal(err)
	}
	if !CancelOperation() {
		t.Fatal("nothing to cancel")
	}
	select {
	case msg := <-result:
		if !errors.Is(msg.Err, ErrCancelled) {
			t.Errorf("err = %v, want ErrCancelled", msg.Err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running after cancel")
	}
	for range 50 {
		if syscall.Kill(child, 0) != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if syscall.Kill(child, 0) == nil {
		t.Error("the tool's child process survived")
	}
	if CancelOperation() {
		t.Error("cancel should report false once nothing runs")
	}
}

func TestStreamLiveShowsPrompts(t *testing.T) {
	r, w := io.Pipe()
	logs := make(chan LogLine, 16)
	done := make(chan struct{})
	go func() { streamLive(r, logs); close(done) }()
	next := func() string {
		select {
		case l := <-logs:
			return l.Text
		case <-time.After(3 * time.Second):
			t.Fatal("no output")
			return ""
		}
	}
	io.WriteString(w, "boot\r\nname: ")
	if a, b := next(), next(); a != "boot" || b != "name: " {
		t.Errorf("got %q, %q", a, b)
	}
	io.WriteString(w, "hel")
	io.WriteString(w, "lo\n")
	if got := next(); got != "hello" {
		t.Errorf("split line arrived as %q", got)
	}
	w.Close()
	<-done
}
