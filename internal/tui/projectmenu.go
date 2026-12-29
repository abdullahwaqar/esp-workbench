package tui

import (
	"fmt"
	"strings"

	idf "espworkbench/internal/espworkbench"

	"github.com/charmbracelet/x/ansi"

	tea "github.com/charmbracelet/bubbletea"
)

// One idf.py command in the project menu.
type projectCommand struct {
	label string
	note  string // what it does, shown while highlighted
	args  []string
	state AppState

	needsPort   bool
	interactive bool // takes over the terminal while it runs
	picksTarget bool // opens the target list instead of running
}

var projectCommands = []projectCommand{
	{label: "full clean + build", args: []string{"fullclean", "build"}, state: StateBuilding,
		note: "deletes build output and downloaded components, then rebuilds everything"},
	{label: "clean", args: []string{"clean"}, state: StateCleaning,
		note: "deletes compiled files, keeps the cmake configuration"},
	{label: "full clean", args: []string{"fullclean"}, state: StateCleaning,
		note: "deletes build output and downloaded components. sdkconfig is kept"},
	{label: "full clean + build + flash", args: []string{"fullclean", "build", "flash"}, state: StateFlashing,
		needsPort: true,
		note:      "rebuilds everything, then writes it to the active device"},
	{label: "flash app only", args: []string{"app-flash"}, state: StateFlashing,
		needsPort: true,
		note:      "builds and writes just the app. faster than a full flash"},
	{label: "menuconfig", args: []string{"menuconfig"}, state: StateConfiguring, interactive: true,
		note: "edits sdkconfig full screen. you return here when it closes"},
	{label: "set target", args: []string{"set-target"}, state: StateConfiguring, picksTarget: true,
		note: "switches chip. clears the build folder and creates a new sdkconfig"},
	{label: "reconfigure", args: []string{"reconfigure"}, state: StateConfiguring,
		note: "re-runs cmake. use it after adding files or components"},
	{label: "size", args: []string{"size"}, state: StateMeasuring,
		note: "shows flash and ram use. builds first if needed"},
	{label: "size by component", args: []string{"size-components"}, state: StateMeasuring,
		note: "shows which components use the most space"},
	{label: "merge into one .bin", args: []string{"merge-bin"}, state: StateMerging,
		note: "writes build/merged-binary.bin, which x can flash"},
}

// Chips set-target accepts without --preview in current esp-idf releases.
// Older releases know fewer, and idf.py says so when one isn't supported.
var idfTargets = []string{
	"esp32", "esp32s2", "esp32s3", "esp32c2", "esp32c3", "esp32c5",
	"esp32c6", "esp32c61", "esp32h2", "esp32p4",
}

func isCurrentTarget(project idf.ProjectContext, target string) bool {
	return strings.ReplaceAll(project.Target, "-", "") == target
}

func (model Model) menuLength() int {
	if model.targetMode {
		return len(idfTargets)
	}
	return len(projectCommands)
}

func (model Model) handleMenuKey(keyName string) (Model, tea.Cmd) {
	switch keyName {
	case "esc", "q", "backspace", "left", "h":
		if model.targetMode {
			model.targetMode = false
		} else {
			model.menuMode = false
		}
	case "c":
		model.menuMode, model.targetMode = false, false
	case "up", "k", "down", "j", "home", "g", "end", "G":
		cursor := &model.menuCursor
		if model.targetMode {
			cursor = &model.targetCursor
		}
		switch keyName {
		case "up", "k":
			*cursor = max(*cursor-1, 0)
		case "down", "j":
			*cursor = min(*cursor+1, model.menuLength()-1)
		case "home", "g":
			*cursor = 0
		default:
			*cursor = model.menuLength() - 1
		}
	case "enter", "right", "l":
		if model.targetMode {
			return model.runProjectCommand(projectCommand{
				label: "set target",
				args:  []string{"set-target", idfTargets[model.targetCursor]},
				state: StateConfiguring,
			})
		}
		command := projectCommands[model.menuCursor]
		if command.picksTarget {
			model.targetMode = true
			model.targetCursor = 0
			for i, target := range idfTargets {
				if isCurrentTarget(model.project, target) {
					model.targetCursor = i
				}
			}
			return model, nil
		}
		return model.runProjectCommand(command)
	}
	return model, nil
}

func (model Model) runProjectCommand(command projectCommand) (Model, tea.Cmd) {
	model, ok := model.requireProject(command.label)
	if !ok {
		return model, nil
	}
	args := command.args
	if command.needsPort {
		if model, ok = model.requireIdleWithPort(command.label); !ok {
			return model, nil
		}
		args = append([]string{"-p", model.idfPort}, args...)
	}
	model.menuMode, model.targetMode = false, false
	if command.interactive {
		return model.startOperation(command.state, idf.RunInteractiveIDFCmd(model.project.Path, args, model.logChannel))
	}
	return model.startOperation(command.state, idf.RunIDFCommand(model.project.Path, args, model.logChannel))
}

func (model Model) viewMenuPanel(width int, height int) string {
	innerW, innerH := innerSize(width, height)

	title, cursor, note, action := "project", model.menuCursor, "", "run"
	rows := make([]string, 0, model.menuLength())
	if model.targetMode {
		title, cursor, action = "set target", model.targetCursor, "set target"
		note = "clears the build folder and creates a new sdkconfig. the current one is kept as sdkconfig.old"
		for _, target := range idfTargets {
			if isCurrentTarget(model.project, target) {
				target += "  (current)"
			}
			rows = append(rows, target)
		}
	} else {
		selected := projectCommands[cursor]
		note = selected.note
		if selected.picksTarget {
			action = "choose"
		}
		for _, command := range projectCommands {
			row := command.label
			if command.needsPort && model.idfPort == "" {
				row += "  (needs a device)"
			}
			rows = append(rows, row)
		}
	}

	meta := mutedStyle.Render(fmt.Sprintf("%d/%d", cursor+1, len(rows)))
	lines := panelHeader(title, meta, innerW, true)

	footer := []string{separatorLine(innerW)}
	if !model.targetMode {
		selected := projectCommands[cursor]
		text := "idf.py " + strings.Join(selected.args, " ")
		if selected.needsPort && model.idfPort != "" {
			text = "idf.py -p " + model.idfPort + " " + strings.Join(selected.args, " ")
		}
		footer = append(footer, accentStyle.Render(ansi.Truncate(text, innerW, ellipsis)))
	}
	noteStyle := mutedStyle
	if model.targetMode {
		noteStyle = logWarnStyle
	}
	footer = append(footer, wrapText(note, innerW, "", noteStyle)...)
	footer = append(footer, keyHint("enter", action)+mutedStyle.Render(hintSeparator)+keyHint("esc", "back"))

	start, end := listWindow(len(rows), cursor, max(innerH-len(lines)-len(footer), 1))
	if start > 0 {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("↑ %d more", start)))
	}
	for i := start; i < end; i++ {
		if i == cursor {
			lines = append(lines, selectedRowStyle.Width(innerW).Render(ansi.Truncate("› "+rows[i], innerW, ellipsis)))
		} else {
			lines = append(lines, textStyle.Render("  "+rows[i]))
		}
	}
	if end < len(rows) {
		lines = append(lines, mutedStyle.Render(fmt.Sprintf("↓ %d more", len(rows)-end)))
	}
	return renderPanel(padTo(lines, footer, innerH), width, height, true)
}
