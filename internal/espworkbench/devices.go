package espworkbench

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Shown in place of a chip name when the port couldn't be opened.
const (
	chipBusy     = "[BUSY]"
	chipNoAccess = "[NO ACCESS]"
)

func scanPorts() []string {
	var ports []string
	switch runtime.GOOS {
	case "linux":
		for _, pattern := range []string{"/dev/ttyUSB*", "/dev/ttyACM*"} {
			matches, _ := filepath.Glob(pattern)
			ports = append(ports, matches...)
		}
	case "darwin":
		for _, pattern := range []string{
			"/dev/cu.usbserial*",
			"/dev/cu.SLAB_USBtoUART*",
			"/dev/cu.usbmodem*",
			"/dev/cu.wchusbserial*",
		} {
			matches, _ := filepath.Glob(pattern)
			ports = append(ports, matches...)
		}
	case "windows":
		output, err := exec.Command("cmd", "/c", "mode").Output()
		if err == nil {
			for _, line := range strings.Split(string(output), "\r\n") {
				line = strings.TrimSpace(line)
				if strings.HasPrefix(line, "COM") && strings.HasSuffix(line, ":") {
					ports = append(ports, strings.TrimSuffix(line, ":"))
				}
			}
		}
	}
	return ports
}

// Runs esptool.py to read chip info from a port (3s timeout).
func probeChip(port string) (chipType string, macAddr string) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	cmd := Toolchain().CommandContext(ctx, "esptool.py", "--port", port, "--no-stub", "chip_id")
	output, err := cmd.CombinedOutput()
	if err != nil {
		outputString := string(output)

		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			return "[TIMEOUT]", ""
		case strings.Contains(outputString, "Permission denied"):
			return chipNoAccess, ""
		case strings.Contains(outputString, "could not open port"),
			strings.Contains(outputString, "Could not exclusively lock port"):
			return chipBusy, ""
		case strings.Contains(outputString, "timeout"):
			return "[TIMEOUT]", ""
		default:
			return "[UNKNOWN]", ""
		}
	}

	return parseChipInfo(string(output))
}

// esptool v4 prints "Chip is ESP32-S3 (QFN56) (revision v0.2)", v5 prints
// "Chip type:          ESP32-S3 (QFN56) (revision v0.2)".
var chipRegex = regexp.MustCompile(`Chip (?:is|type:)\s+(.+)`)

func parseChipInfo(output string) (chipType string, macAddr string) {
	chipType = "ESP32"
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if match := chipRegex.FindStringSubmatch(line); match != nil {
			// strip "(revision x.y)" suffix — it wraps in narrow panels and adds little value
			chipType, _, _ = strings.Cut(match[1], " (revision")
		}
		if idx := strings.Index(line, "MAC: "); idx >= 0 {
			macAddr = strings.TrimSpace(line[idx+5:])
		}
	}
	return
}

// Lists serial ports and identifies the chip on each. Probing resets the
// board, so ports already in known keep their earlier result; pass nil to
// probe everything again.
func ScanDevicesCmd(known []Device) tea.Cmd {
	return func() tea.Msg {
		return DevicesScannedMsg(identifyPorts(scanPorts(), known, probeChip))
	}
}

func identifyPorts(ports []string, known []Device, probe func(string) (string, string)) []Device {
	devices := make([]Device, 0, len(ports))
	for _, port := range ports {
		index := slices.IndexFunc(known, func(d Device) bool { return d.Port == port })
		// these two failed before reaching the board, and clear up by themselves
		if index >= 0 && known[index].ChipType != chipBusy && known[index].ChipType != chipNoAccess {
			devices = append(devices, known[index])
			continue
		}
		chipType, macAddr := probe(port)
		devices = append(devices, Device{Port: port, ChipType: chipType, MAC: macAddr})
	}
	return devices
}

func TickCmd() tea.Cmd {
	return tea.Tick(5*time.Second, func(timestamp time.Time) tea.Msg {
		return TickMsg{
			Timestamp: timestamp,
		}
	})
}
