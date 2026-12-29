# esp-workbench

TUI for ESP32 development with ESP-IDF.

<div align="center">
  <img src="docs/demo.gif" alt="Demo">
</div>

## Features

- Auto-scans connected ESP32 devices on Linux, macOS, Windows
- Live streaming logs with color-coded severity (error / warn / success / system)
- One-key operations: build, flash, build+flash, monitor, erase
- Serial monitor streams directly into the log panel — no terminal handoff, so build/flash/monitor output all live in one continuous, scrollable history
- Tab navigation between panels
- Chip detection via `esptool.py` — shows chip model and MAC address
- Project context awareness — reads CMakeLists.txt, sdkconfig, components
- Automatic serial permission handling on Linux (dialout group check + temporary fix)
- Single binary

## Prerequisites

- Go 1.24.2+ (to build from source)
- ESP-IDF, either activated (`idf.py` in `$PATH`) or installed where esp-workbench can find and activate it: `$IDF_PATH`, an ESP-IDF Installation Manager (EIM) install, `~/esp/esp-idf`, `~/esp-idf` or `/opt/esp-idf`
- `esptool.py` in `$PATH` (bundled with ESP-IDF, v4 or v5)
- Linux or macOS (the serial monitor uses a pseudo-terminal via `github.com/creack/pty`, which has no Windows implementation — build/flash/erase still work on Windows, monitor does not)

## Building

```bash
# build the binary
make build

# run directly
make run

# install globally to $GOPATH/bin
make install

# format, lint, test, and build
make all

# development mode with race detector
make dev

# see all targets
make help
```

Manual build:

```bash
go build -o esp-workbench ./cmd/app
./esp-workbench
```

## Usage

```bash
# default: use current directory as project
esp-workbench

# specify a project path
esp-workbench /path/to/my-esp32-app
esp-workbench --project ~/projects/weather-station

# show version
esp-workbench --version
```

## Keybindings

| Key                    | Action                                                             |
| ---------------------- | ------------------------------------------------------------------ |
| `Tab` / `Shift+Tab`    | Move focus between the device list and the log                     |
| `up` / `down` or `j/k` | Choose a device, or scroll the log when it has focus               |
| `PgUp` / `PgDn`        | Page through the log                                               |
| `Home` / `End`         | Jump to the oldest output / back to following new output           |
| `enter`                | Use the highlighted device                                         |
| `b`                    | Build (`idf.py build`)                                             |
| `f`                    | Flash (`idf.py -p <port> flash`)                                   |
| `a`                    | Build + Flash in one shot                                          |
| `m`                    | Start serial monitor; press again to stop                          |
| `i`                    | Type to the device while the monitor runs                           |
| `esc`                  | Cancel the running operation (press twice)                         |
| `e`                    | Erase entire flash (asks first, `enter` to erase, `esc` to cancel) |
| `c`                    | Project menu: clean, full clean, menuconfig, size and more         |
| `x`                    | Browse and flash an existing binary                                |
| `p`                    | Read and visualize the device's partition table                    |
| `r`                    | Rescan devices                                                     |
| `l`                    | Clear log pane                                                     |
| `q`                    | Quit (while an operation runs, press `q` twice)                    |
| `Ctrl+C`               | Quit immediately                                                   |

When a key can't run (no device selected, another operation running), the
footer says why and what to do instead.

The log follows new output while it's scrolled to the bottom. Scroll up to
read and it stays put, with a "↓ N more" cue in its title; press `End` to
follow again.

### Devices

If exactly one board is connected it's selected automatically. With several,
nothing is selected until you pick one, because `f` flashes without asking.
If the active board is unplugged it's dropped from the target, so flash and
erase can never point at a port that's gone.

Identifying a chip resets the board, so each port is probed once, when it
first appears. If you swap boards on the same port, press `r` to probe again.

### Terminal size

The layout needs at least 80×16. In a smaller window esp-workbench shows a
resize message and ignores every key except `q`. Colors adapt to light and
dark terminal backgrounds.

### Project menu (`c`)

Runs other `idf.py` commands on the detected project. Choose with `up/down`
and press `enter`; the panel shows the exact command first.

| Entry                      | Command                                       |
| -------------------------- | --------------------------------------------- |
| full clean + build         | `idf.py fullclean build`                      |
| clean                      | `idf.py clean`                                |
| full clean                 | `idf.py fullclean`                            |
| full clean + build + flash | `idf.py -p <port> fullclean build flash`      |
| flash app only             | `idf.py -p <port> app-flash`                  |
| menuconfig                 | `idf.py menuconfig` (takes over the terminal) |
| set target                 | `idf.py set-target <chip>`, chosen from a list |
| reconfigure                | `idf.py reconfigure`                          |
| size / size by component   | `idf.py size` / `idf.py size-components`      |
| merge into one .bin        | `idf.py merge-bin`                            |

`set target` clears the build folder and creates a new `sdkconfig`; ESP-IDF
keeps the previous one as `sdkconfig.old`.

### Serial monitor (`m`)

Runs `idf.py monitor` attached to a pseudo-terminal and streams its output
straight into the log panel, colorized the same way as every other command.
Press `m` again to stop — this sends the same Ctrl+] byte `idf_monitor`
listens for on a real terminal, so it exits through its own cleanup path
(closing the serial port cleanly) rather than being killed.

Because the monitor owns the serial port for as long as it's running,
automatic device rescanning is paused while any operation (build, flash,
monitor, erase) is active, and resumes once you're back to idle. This
avoids intermittent chip-detection probes contending with the monitor (or
flasher) for exclusive access to the port.

Press `i` to type to the device: `enter` sends the line, `esc` stops typing.
This is for firmware that reads input, such as an ESP-IDF console (`esp>`)
or a setup prompt. The monitor's own shortcuts (Ctrl+T menu, etc.) aren't
forwarded.

### Cancelling

Press `esc` twice to cancel a running operation. The tool and everything it
started (cmake, ninja, compilers) gets the same interrupt as Ctrl+C, and is
killed if it hasn't stopped after 5 seconds. Quitting stops it as well.
Cancelling a flash or erase can leave the board unable to boot until you
flash it again.

### Flash an existing binary (`x`)

Opens a file browser starting in the project's `build/` directory (or the
project root if no build exists yet). Navigate with `up/down`, descend into
a directory with `enter`, go back up with `backspace`. If `flasher_args.json`
is present in the current directory, a `[full flash]` entry appears at the
top — selecting it flashes every component at the exact addresses idf.py
computed, in one shot.

For a single `.bin`, the address is inferred: a merged image (it carries a
partition table at 0x8000) goes to `0x0`; `bootloader*.bin` goes to the
bootloader offset for your project's target (`0x1000` on ESP32/ESP32-S2,
`0x2000` on ESP32-P4/C5, `0x0` on the rest); `partition*.bin` to `0x8000`;
`ota_data*.bin` to `0xd000`; anything else to `0x10000`. Always check the
address on the confirmation screen. Selecting any `.bin` file or `[full flash]` does not
flash immediately: it opens a confirmation screen showing the file, the
flash address, and the target device, requiring a second deliberate `enter`
before anything is written. `esc` cancels at any point.

### Visualize partitions (`p`)

Reads the partition table directly off the connected device — not from your
project files, from the chip itself — and renders it as a proportional usage
bar plus a detail list (name, type, offset, size, percentage of flash). Also
detects the physical flash chip size via `esptool.py flash_id` so the bar
reflects real usage, including free space. Press `r` inside this view to
re-read, `esc` to go back.

## Project Detection

esp-workbench reads the project directory at startup, after every operation
and every few seconds while idle, and displays:

- **target chip** — from `sdkconfig` `CONFIG_IDF_TARGET` (most reliable), falling back to `sdkconfig.defaults`, then `CMakeLists.txt`
- **configured / not configured** — whether `sdkconfig` exists (i.e. `idf.py menuconfig` has been run)
- **component count** — number of subdirectories in `components/` that contain a `CMakeLists.txt`
- **partition table** — name of any `*partition*.csv` found in the project root
- **version** — from `project(...VERSION x.y.z)` in CMakeLists, or `CONFIG_APP_PROJECT_VER` in sdkconfig

If the directory is not a valid ESP-IDF project (missing `CMakeLists.txt` or `main/`), the header shows what is missing.

Note: the `partitions: *.csv` field above only names a custom partition CSV
checked into the project — it does not read the device. For the actual,
currently-flashed partition layout on the chip, use `p` (see Keybindings).

## Permission Handling (Linux)

If a device is not readable, esp-workbench:

1. Diagnoses the problem (not in dialout group vs wrong device permissions)
2. Attempts an automatic temporary fix via `pkexec chmod a+rw <port>`
3. Falls back to `sudo chmod a+rw <port>`
4. If all automatic fixes fail, prints the exact command to run manually

This same flow runs automatically before starting the serial monitor, not
just build/flash/erase.

Permanent fix (run once, then log out and back in):

```bash
sudo usermod -aG dialout $USER
```

## Troubleshooting

**No devices found**

- Press `r` to manually trigger a scan
- Ensure `esptool.py` is in `$PATH`
- Check the USB cable and device connection

**Build fails with missing imports**

```bash
go mod tidy
go mod download
```

**Monitor fails with "Could not exclusively lock port"**

This means something else briefly held the port open while `idf_monitor`
was starting. Auto-rescan is paused during active operations specifically
to prevent this — if you still see it, make sure you're on a build that
includes the idle-only rescan gate (rescanning should only ever happen
while the app is idle, never mid-build/flash/monitor).

**Terminal rendering issues**

- Ensure the terminal supports ANSI colors
- Try resizing the window (layout reflows on resize)
- On Windows, use Windows Terminal rather than cmd.exe

## Recording the demo

`docs/demo.gif` is recorded with [VHS](https://github.com/charmbracelet/vhs)
against a simulated toolchain, so no board is needed. `demo/sim/bin` holds
fake `idf.py` and `esptool.py` scripts that print realistic build, flash,
monitor and partition output, and `demo/sim/setup.sh` creates a sample
project plus two fake serial ports (`/dev/ttyUSB0`, `/dev/ttyACM0`).

```bash
# needs vhs, ttyd, ffmpeg and (optionally) gifsicle; Linux only
make demo
```

Edit `demo/demo.tape` to change the script, timing or theme.
