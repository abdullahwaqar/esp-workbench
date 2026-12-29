package espworkbench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
)

type ToolchainEnv struct {
	Found        bool
	Version      string   // as printed by idf.py --version, e.g. "ESP-IDF v5.5.1"
	ExportScript string   // script the environment came from, "" if already active
	Env          []string // environment for child processes, nil to inherit ours
	Err          error
}

type ToolchainReadyMsg ToolchainEnv

var (
	toolchainOnce sync.Once
	toolchain     ToolchainEnv
)

func Toolchain() ToolchainEnv {
	toolchainOnce.Do(func() {
		toolchain = detectToolchain()
	})
	return toolchain
}

// Detection starts Python at least once, which takes a second or more, so it
// runs as a command instead of holding up the first frame.
func DetectToolchainCmd() tea.Cmd {
	return func() tea.Msg { return ToolchainReadyMsg(Toolchain()) }
}

func detectToolchain() ToolchainEnv {
	if version, ok := idfVersion(ToolchainEnv{}); ok {
		return ToolchainEnv{Found: true, Version: version}
	}

	// a candidate can exist and still not work (IDF_PATH often points at an
	// install whose export.sh was never set up), so try them all
	homeDir, _ := os.UserHomeDir()
	for _, script := range exportScripts(homeDir) {
		env, err := captureEnv(script)
		if err != nil {
			continue
		}
		candidate := ToolchainEnv{Found: true, ExportScript: script, Env: env}
		if version, ok := idfVersion(candidate); ok {
			candidate.Version = version
			return candidate
		}
	}

	return ToolchainEnv{Err: errors.New("idf.py is not runnable, and no working esp-idf activation script was found; activate your esp-idf environment before running esp-workbench")}
}

func idfVersion(toolchain ToolchainEnv) (string, bool) {
	output, err := toolchain.Command("idf.py", "--version").Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(output)), true
}

// Existing activation scripts, best candidate first.
func exportScripts(homeDir string) []string {
	var candidates []string

	if idfPath := os.Getenv("IDF_PATH"); idfPath != "" {
		candidates = append(candidates, filepath.Join(idfPath, "export.sh"))
	}

	// ESP-IDF Installation Manager (EIM) records its installs in a JSON file
	// and generates one activation script per version
	if toolsPath := os.Getenv("IDF_TOOLS_PATH"); toolsPath != "" {
		candidates = append(candidates, eimScripts(filepath.Join(toolsPath, "eim_idf.json"))...)
	}
	if homeDir != "" {
		candidates = append(candidates, eimScripts(filepath.Join(homeDir, ".espressif", "tools", "eim_idf.json"))...)
		candidates = append(candidates,
			filepath.Join(homeDir, "esp", "esp-idf", "export.sh"),
			filepath.Join(homeDir, "esp-idf", "export.sh"),
			filepath.Join(homeDir, ".espressif", "esp-idf", "export.sh"),
		)
	}

	candidates = append(candidates,
		"/opt/esp-idf/export.sh",
		"/usr/local/esp-idf/export.sh",
	)

	var existing []string
	for _, candidate := range candidates {
		if slices.Contains(existing, candidate) {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			existing = append(existing, candidate)
		}
	}
	return existing
}

// Activation scripts listed in an eim_idf.json, the selected version first.
func eimScripts(path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var config struct {
		Selected  string `json:"idfSelectedId"`
		Installed []struct {
			ID     string `json:"id"`
			Script string `json:"activationScript"`
		} `json:"idfInstalled"`
	}
	if json.Unmarshal(data, &config) != nil {
		return nil
	}
	var scripts []string
	for _, install := range config.Installed {
		if install.Script == "" {
			continue
		}
		if install.ID == config.Selected {
			scripts = slices.Insert(scripts, 0, install.Script)
		} else {
			scripts = append(scripts, install.Script)
		}
	}
	return scripts
}

// Sources script once and returns the environment it leaves behind. Sourcing
// it again for every command would add seconds to each one, more than the
// whole time budget of a chip probe.
func captureEnv(script string) ([]string, error) {
	// not every env supports -0; without it, fall back to one per line
	cmd := exec.Command("bash", "-c",
		fmt.Sprintf("source %s > /dev/null 2>&1; env -0 2>/dev/null || env", shellQuote(script)))
	// EIM's script otherwise starts a component registry download
	cmd.Env = append(os.Environ(), "EIM_SKIP_REGISTRY_SYNC=1")
	output, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseEnv(output), nil
}

func parseEnv(output []byte) []string {
	separator := []byte{0}
	if !bytes.Contains(output, separator) {
		separator = []byte{'\n'}
	}
	var env []string
	for _, entry := range bytes.Split(output, separator) {
		name, _, ok := strings.Cut(string(entry), "=")
		// these describe the capturing shell, not the toolchain
		if !ok || name == "" || slices.Contains([]string{"PWD", "OLDPWD", "SHLVL", "_"}, name) {
			continue
		}
		env = append(env, string(entry))
	}
	return env
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// Builds a command for name+args that runs in the toolchain's environment,
// so the user doesn't have to activate esp-idf manually.
func (toolchain ToolchainEnv) Command(name string, args ...string) *exec.Cmd {
	return toolchain.CommandContext(context.Background(), name, args...)
}

func (toolchain ToolchainEnv) CommandContext(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, toolchain.lookPath(name), args...)
	env := toolchain.Env
	if env == nil {
		env = os.Environ()
	}
	// Python holds back piped output until it exits, which would show
	// idf.py's own messages after the output of the tools it ran
	cmd.Env = append(slices.Clone(env), "PYTHONUNBUFFERED=1")
	return cmd
}

// exec.Command searches our own PATH, not the one in cmd.Env, so tools that
// only the captured environment can see have to be resolved here. Returns
// name unchanged when it isn't found, which makes starting it report that.
func (toolchain ToolchainEnv) lookPath(name string) string {
	if toolchain.Env == nil || runtime.GOOS == "windows" {
		return name
	}
	for _, entry := range toolchain.Env {
		path, ok := strings.CutPrefix(entry, "PATH=")
		if !ok {
			continue
		}
		for _, dir := range filepath.SplitList(path) {
			candidate := filepath.Join(dir, name)
			if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
				return candidate
			}
		}
	}
	return name
}
