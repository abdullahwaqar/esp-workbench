package espworkbench

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type ProjectContext struct {
	Path string
	Name string

	// true when CMakeLists.txt + main/ both present
	IsValid   bool
	HasCMake  bool
	CMakePath string
	HasMain   bool

	// sdkconfig CONFIG_IDF_TARGET takes precedence over CMakeLists
	Target      string
	Description string

	// sdkconfig present → project has been configured
	HasSDKConfig bool

	// sdkconfig.defaults present
	HasSDKDefaults bool
	HasComponents  bool
	ComponentCount int

	// filename of custom partition CSV, empty if none
	PartitionTable string

	// from project() VERSION or sdkconfig CONFIG_APP_PROJECT_VER
	ProjectVersion string
}

type ProjectLoadedMsg ProjectContext

// Re-reads the project, since builds, menuconfig and set-target change it.
func LoadProjectCmd(projectPath string) tea.Cmd {
	return func() tea.Msg { return ProjectLoadedMsg(LoadProjectContext(projectPath)) }
}

func LoadProjectContext(projectPath string) ProjectContext {
	project := ProjectContext{
		Path:   projectPath,
		Name:   filepath.Base(projectPath),
		Target: "esp32",
	}

	cmakePath := filepath.Join(projectPath, "CMakeLists.txt")
	if _, err := os.Stat(cmakePath); err == nil {
		project.HasCMake = true
		project.CMakePath = cmakePath
		project.Description = parseDescriptionFromCMake(cmakePath)
		project.ProjectVersion = parseVersionFromCMake(cmakePath)
		project.Target = parseTargetFromCMake(cmakePath)
	}

	if info, err := os.Stat(filepath.Join(projectPath, "main")); err == nil && info.IsDir() {
		project.HasMain = true
	}

	project.IsValid = project.HasCMake && project.HasMain

	// sdkconfig gives us more reliable target + version once the project has been configured
	sdkconfigPath := filepath.Join(projectPath, "sdkconfig")
	if _, err := os.Stat(sdkconfigPath); err == nil {
		project.HasSDKConfig = true
		if target := parseTargetFromSDKConfig(sdkconfigPath); target != "" {
			project.Target = target
		}
		if ver := parseVersionFromSDKConfig(sdkconfigPath); ver != "" {
			project.ProjectVersion = ver
		}
	}

	defaultsPath := filepath.Join(projectPath, "sdkconfig.defaults")
	if _, err := os.Stat(defaultsPath); err == nil {
		project.HasSDKDefaults = true
		// what the first build will use, until sdkconfig exists
		if target := parseTargetFromSDKConfig(defaultsPath); target != "" && !project.HasSDKConfig {
			project.Target = target
		}
	}

	if info, err := os.Stat(filepath.Join(projectPath, "components")); err == nil && info.IsDir() {
		count := countComponents(filepath.Join(projectPath, "components"))
		if count > 0 {
			project.HasComponents = true
			project.ComponentCount = count
		}
	}

	project.PartitionTable = findPartitionTable(projectPath)

	return project
}

// Returns a short human-readable status string for the project.
func (p ProjectContext) ValidityLabel() string {
	if p.IsValid {
		return "valid esp-idf project"
	}
	var missing []string
	if !p.HasCMake {
		missing = append(missing, "CMakeLists.txt")
	}
	if !p.HasMain {
		missing = append(missing, "main/")
	}
	if len(missing) == 0 {
		return "no esp-idf project"
	}
	return fmt.Sprintf("missing %s", strings.Join(missing, ", "))
}

func parseTargetFromSDKConfig(sdkconfigPath string) string {
	file, err := os.Open(sdkconfigPath)
	if err != nil {
		return ""
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "CONFIG_IDF_TARGET=") {
			raw := strings.Trim(strings.TrimPrefix(line, "CONFIG_IDF_TARGET="), `"`)
			return normalizeTarget(raw)
		}
	}
	return ""
}

func parseVersionFromSDKConfig(sdkconfigPath string) string {
	file, err := os.Open(sdkconfigPath)
	if err != nil {
		return ""
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "CONFIG_APP_PROJECT_VER=") {
			return strings.Trim(strings.TrimPrefix(line, "CONFIG_APP_PROJECT_VER="), `"`)
		}
	}
	return ""
}

var compactTarget = regexp.MustCompile(`^esp32([a-z]\d+)$`)

// Maps sdkconfig raw values ("esp32s3", "esp32c61") to hyphenated form
// ("esp32-s3", "esp32-c61"). Already-hyphenated and plain "esp32" pass through.
func normalizeTarget(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	if m := compactTarget.FindStringSubmatch(raw); m != nil {
		return "esp32-" + m[1]
	}
	return raw
}

var versionRegex = regexp.MustCompile(`(?i)project\s*\(\s*\w+\s+VERSION\s+([\d.]+)`)

func parseVersionFromCMake(cmakePath string) string {
	content, err := os.ReadFile(cmakePath)
	if err != nil {
		return ""
	}
	if matches := versionRegex.FindSubmatch(content); len(matches) >= 2 {
		return string(matches[1])
	}
	return ""
}

var cmakeTargetRegex = regexp.MustCompile(`(?i)set\s*\(\s*IDF_TARGET\s+"?(esp32[a-z0-9-]*)"?`)

// Looks for an explicit set(IDF_TARGET ...) call, the authoritative way to
// pin the target in CMakeLists before project(). Defaults to esp32.
func parseTargetFromCMake(cmakePath string) string {
	content, err := os.ReadFile(cmakePath)
	if err != nil {
		return "esp32"
	}
	if m := cmakeTargetRegex.FindSubmatch(content); m != nil {
		return normalizeTarget(string(m[1]))
	}
	return "esp32"
}

func parseDescriptionFromCMake(cmakePath string) string {
	content, err := os.ReadFile(cmakePath)
	if err != nil {
		return ""
	}
	for i, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "#") {
			text := strings.TrimSpace(strings.TrimPrefix(line, "#"))
			if text != "" && i < 5 {
				return text
			}
		}
	}
	return ""
}

// Counts subdirectories inside components/ that contain a CMakeLists.txt,
// which is the standard indicator of a real ESP-IDF component.
func countComponents(componentsPath string) int {
	entries, err := os.ReadDir(componentsPath)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		cmakePath := filepath.Join(componentsPath, entry.Name(), "CMakeLists.txt")
		if _, err := os.Stat(cmakePath); err == nil {
			count++
		}
	}
	return count
}

// Looks for a CSV file in the project root that names a custom partition table.
func findPartitionTable(projectPath string) string {
	entries, err := os.ReadDir(projectPath)
	if err != nil {
		return ""
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".csv") && strings.Contains(lower, "partition") {
			return name
		}
	}
	return ""
}
