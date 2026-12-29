package tui

import (
	"os"
	"strings"
	"testing"

	idf "espworkbench/internal/espworkbench"

	tea "github.com/charmbracelet/bubbletea"
)

func TestCancelNeedsTwoPresses(t *testing.T) {
	m := withDevice(newTestModel(t, 80, 24))
	m.state = StateFlashing
	if !strings.Contains(plainView(m), "esc cancel") {
		t.Error("footer should offer cancel while busy")
	}
	m = press(m, "esc")
	if !m.cancelArmed || m.notice == nil || !strings.Contains(m.notice.Text, "press esc again") {
		t.Fatalf("first esc should ask, notice=%+v", m.notice)
	}
	assertFits(t, "cancel armed", m)
	if press(m, "down").cancelArmed {
		t.Error("another key should disarm cancel")
	}
	// no process exists in this test, so there is nothing to stop yet
	m = press(m, "esc")
	if m.cancelling || !strings.Contains(m.notice.Text, "still starting") {
		t.Errorf("notice=%+v", m.notice)
	}
	m = update(m, idf.OperationDoneMsg{Err: idf.ErrCancelled})
	if m.isBusy() || m.lastErr != nil || !strings.Contains(renderLogs(m.logs, 200), "may not boot") {
		t.Error("a cancelled flash is not a failure, but should warn about the board")
	}
}

func TestTypingToDevice(t *testing.T) {
	m := withDevice(newTestModel(t, 80, 24))
	if m = press(m, "i"); m.typing || m.notice == nil {
		t.Fatal("i without a monitor should explain itself")
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	m.state = StateMonitoring
	m.monitorPty = w
	m = press(m, "i", "q", "b", "m", "x", "backspace")
	m = update(m, tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
	m = press(m, "é")
	if m.typedText != "qbm é" || m.state != StateMonitoring {
		t.Fatalf("typed %q, state %v: command keys must be plain text here", m.typedText, m.state)
	}
	m, cmd := pressCmd(m, "enter")
	cmd()
	buf := make([]byte, 32)
	n, _ := r.Read(buf)
	if string(buf[:n]) != "qbm é\r" || m.typedText != "" || !m.typing {
		t.Errorf("sent %q, left %q", buf[:n], m.typedText)
	}
	long := press(m, strings.Repeat("abc", 60)+"END")
	assertFits(t, "typing a long line", long)
	if !strings.Contains(plainView(long), "END█") {
		t.Error("the end of a long line should stay visible")
	}
	if press(m, "esc").typing {
		t.Error("esc should stop typing")
	}
	if update(m, idf.MonitorDoneMsg{}).typing {
		t.Error("typing should end with the monitor")
	}
}
