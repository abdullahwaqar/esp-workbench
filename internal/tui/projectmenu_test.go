package tui

import (
	"slices"
	"strings"
	"testing"

	idf "espworkbench/internal/espworkbench"
)

func menuIndex(t *testing.T, args string) int {
	t.Helper()
	i := slices.IndexFunc(projectCommands, func(c projectCommand) bool { return strings.Join(c.args, " ") == args })
	if i < 0 {
		t.Fatalf("no menu entry runs %q", args)
	}
	return i
}

func openMenuAt(t *testing.T, m Model, args string) Model {
	t.Helper()
	m = press(m, "c")
	for range menuIndex(t, args) {
		m = press(m, "down")
	}
	return m
}

func TestMenuRunsCleanCommandsWithoutDevice(t *testing.T) {
	for args, want := range map[string]AppState{
		"fullclean build": StateBuilding,
		"clean":           StateCleaning,
		"fullclean":       StateCleaning,
		"size":            StateMeasuring,
		"reconfigure":     StateConfiguring,
		"menuconfig":      StateConfiguring,
		"merge-bin":       StateMerging,
	} {
		m := openMenuAt(t, newTestModel(t, 120, 40), args)
		if m.state != StateIdle || !m.menuMode {
			t.Fatalf("%s: moving in the menu must not run anything", args)
		}
		m, cmd := pressCmd(m, "enter")
		if m.state != want || m.menuMode || cmd == nil {
			t.Errorf("%s: state=%v menu=%v, want %v and the menu closed", args, m.state, m.menuMode, want)
		}
	}
}

func TestMenuFlashCommandsNeedDevice(t *testing.T) {
	for _, args := range []string{"fullclean build flash", "app-flash"} {
		m := press(openMenuAt(t, newTestModel(t, 120, 40), args), "enter")
		if m.state != StateIdle || m.notice == nil || !strings.Contains(m.notice.Text, "no device selected") {
			t.Errorf("%s without a device: state=%v notice=%+v", args, m.state, m.notice)
		}
		m = openMenuAt(t, withDevice(newTestModel(t, 120, 40)), args)
		if !strings.Contains(plainView(m), "idf.py -p /dev/ttyUSB0 "+args) {
			t.Errorf("%s: the menu should show the exact command and port", args)
		}
		if m = press(m, "enter"); m.state != StateFlashing {
			t.Errorf("%s with a device: state=%v", args, m.state)
		}
	}
}

func TestSetTargetPicksFromList(t *testing.T) {
	m := press(openMenuAt(t, newTestModel(t, 120, 40), "set-target"), "enter")
	if !m.targetMode || m.state != StateIdle {
		t.Fatal("set target should open a list, not run")
	}
	if idfTargets[m.targetCursor] != "esp32s3" {
		t.Errorf("cursor on %s, want the current target", idfTargets[m.targetCursor])
	}
	if view := plainView(m); !strings.Contains(view, "esp32s3  (current)") || !strings.Contains(view, "clears the build folder") {
		t.Error("list should mark the current chip and warn about sdkconfig")
	}
	if back := press(m, "esc"); back.targetMode || !back.menuMode {
		t.Error("esc should return to the menu")
	}
	if m = press(m, "down", "enter"); m.state != StateConfiguring || m.menuMode || m.targetMode {
		t.Errorf("enter should set the target, state=%v", m.state)
	}
}

func TestMenuBlockedWhenBusyOrOutsideProject(t *testing.T) {
	busy := newTestModel(t, 120, 40)
	busy.state = StateBuilding
	if busy = press(busy, "c"); busy.menuMode || busy.notice == nil {
		t.Error("menu opened during a build")
	}
	outside := withDevice(newTestModel(t, 120, 40))
	outside.project = idf.ProjectContext{Path: "/tmp", Name: "tmp"}
	for _, k := range []string{"c", "f", "a"} {
		m := press(outside, k)
		if m.menuMode || m.state != StateIdle || m.notice == nil || !strings.Contains(m.notice.Text, "missing CMakeLists.txt") {
			t.Errorf("%s outside a project: menu=%v state=%v notice=%+v", k, m.menuMode, m.state, m.notice)
		}
	}
}

func TestMenuFitsEveryTerminalSize(t *testing.T) {
	for _, size := range termSizes {
		m := press(withDevice(newTestModel(t, 120, 40)), "c")
		for i := range projectCommands {
			sized := resize(m, size[0], size[1])
			assertFits(t, "project menu", sized)
			if !sized.tooSmall() && !strings.Contains(plainView(sized), "› "+projectCommands[i].label) {
				t.Errorf("%v: highlighted entry %q is not visible", size, projectCommands[i].label)
			}
			m = press(m, "down")
		}
		target := resize(press(openMenuAt(t, newTestModel(t, 120, 40), "set-target"), "enter", "end"), size[0], size[1])
		assertFits(t, "target list", target)
		if !target.tooSmall() && !strings.Contains(plainView(target), "› esp32p4") {
			t.Errorf("%v: last target is not visible", size)
		}
	}
}

func TestEveryCommandVisibleAtMinimumSize(t *testing.T) {
	view := plainView(withDevice(newTestModel(t, 80, 16)))
	for _, c := range primaryCommands {
		if !strings.Contains(view, c.desc) {
			t.Errorf("80x16 hides %q", c.desc)
		}
	}
}

func TestProjectReloadsAfterOperation(t *testing.T) {
	m := newTestModel(t, 120, 40)
	m.state = StateConfiguring
	if _, cmd := updateCmd(m, idf.OperationDoneMsg{}); cmd == nil {
		t.Fatal("finishing an operation should reload the project")
	}
	changed := validProject()
	changed.Target = "esp32-p4"
	if m = update(m, idf.ProjectLoadedMsg(changed)); !strings.Contains(plainView(m), "esp32-p4") {
		t.Error("header still shows the old target")
	}
}

func TestProgressCollapsesPerKind(t *testing.T) {
	m := newTestModel(t, 120, 40)
	for _, line := range []string{
		"[1/900] Building C object a.c.obj",
		"[2/900] Building C object b.c.obj",
		"b.c:3: warning: unused variable",
		"[900/900] Linking",
		"Writing at 0x00010000 ━━       1.0% 1/100 bytes... ",
		"Writing at 0x00010000 ━━━━━━ 100.0% 100/100 bytes... ",
	} {
		m = m.appendLog(idf.LogLine{Text: line})
	}
	if len(m.logs) != 4 {
		t.Errorf("got %d lines, want 4: %+v", len(m.logs), m.logs)
	}
}

func TestTableRowsAreCutNotWrapped(t *testing.T) {
	if got := wrapLine("│ libsoc.a │ 1234 │ 5678 │", 20); len(got) != 1 || !strings.HasPrefix(got[0], "│ libsoc.a │ 1234") {
		t.Errorf("table row became %q", got)
	}
}
