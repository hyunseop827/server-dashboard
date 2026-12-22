package status

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// readText reads a file without the spaces around the text.
// Many files exist only on some computers. Without the file it returns "" and that item is not shown.
func readText(path ...string) string {
	b, err := os.ReadFile(filepath.Join(path...))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readNumber(path ...string) float64 {
	return toFloat(readText(path...))
}

func toFloat(s string) float64 {
	n, _ := strconv.ParseFloat(s, 64)
	return n
}

func toUint(s string) uint64 {
	n, _ := strconv.ParseUint(s, 10, 64)
	return n
}

// Host is the basic information about the server.
type Host struct {
	Name   string   `json:"name"`
	OS     string   `json:"os"`
	IDs    []string `json:"-"` // short name of the system, then of those it is made from: linuxmint, ubuntu, debian
	Kernel string   `json:"kernel"`
	Uptime float64  `json:"uptime"` // seconds since boot
}

func readHost(uptime float64) Host {
	name, _ := os.Hostname()
	h := Host{Name: name, Kernel: readText("/proc/sys/kernel/osrelease"), Uptime: uptime}
	release := map[string]string{}
	for line := range strings.Lines(readText("/etc/os-release")) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		release[key] = strings.Trim(value, `"`)
	}
	h.OS = release["PRETTY_NAME"]
	h.IDs = strings.Fields(release["ID"] + " " + release["ID_LIKE"])
	return h
}

// readUptime reads the first number of "93784.11 742118.93", the seconds since boot.
func readUptime(path string) float64 {
	seconds, _, _ := strings.Cut(readText(path), " ")
	return toFloat(seconds)
}

// CPU is the state of the CPU.
type CPU struct {
	Model   string     `json:"model"`
	Usage   float64    `json:"usage"`   // the whole CPU (%)
	Threads []float64  `json:"threads"` // each thread (%)
	GHz     float64    `json:"ghz"`     // speed now, 0 if unknown
	Load    [3]float64 `json:"load"`    // average number of programs using or waiting for the CPU in 1, 5 and 15 minutes
}

type cpuTime struct {
	busy, total uint64
}

// readCPUTimes reads from /proc/stat how the CPU spent its time since boot.
// Entry 0 is the whole CPU, the others are one thread each. The i5-10210U has 4 cores that run
// 2 threads each, so there are 8. A line looks like this:
//
//	cpu0  user nice system idle iowait irq softirq steal ...
func readCPUTimes(path string) []cpuTime {
	var list []cpuTime
	for line := range strings.Lines(readText(path)) {
		f := strings.Fields(line)
		if len(f) < 9 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var t cpuTime
		for i, v := range f[1:9] {
			t.total += toUint(v)
			if i != 3 && i != 4 { // all time is work except idle and waiting for the disk
				t.busy += toUint(v)
			}
		}
		list = append(list, t)
	}
	return list
}

func readCPU(before, now counters) CPU {
	c := CPU{Threads: []float64{}}
	for i, t := range now.cpu {
		var usage float64
		if i < len(before.cpu) && t.total > before.cpu[i].total && t.busy >= before.cpu[i].busy {
			usage = float64(t.busy-before.cpu[i].busy) / float64(t.total-before.cpu[i].total) * 100
		}
		if i == 0 {
			c.Usage = usage
		} else {
			c.Threads = append(c.Threads, usage)
		}
	}
	for line := range strings.Lines(readText("/proc/cpuinfo")) {
		if key, value, _ := strings.Cut(line, ":"); strings.TrimSpace(key) == "model name" {
			c.Model = strings.TrimSpace(value)
			break
		}
	}
	// Every thread has its own speed, so take the average. The unit is kHz.
	files, _ := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq")
	for _, file := range files {
		c.GHz += readNumber(file) / 1e6 / float64(len(files))
	}
	for i, v := range strings.Fields(readText("/proc/loadavg")) {
		if i < len(c.Load) {
			c.Load[i] = toFloat(v)
		}
	}
	return c
}

// Memory is in bytes.
type Memory struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	SwapTotal uint64 `json:"swapTotal"` // disk space that is used when memory runs out
	SwapUsed  uint64 `json:"swapUsed"`
}

// readMemory reads lines like "MemTotal:  16252928 kB".
func readMemory(path string) Memory {
	kb := make(map[string]uint64)
	for line := range strings.Lines(readText(path)) {
		if f := strings.Fields(line); len(f) >= 2 {
			kb[f[0]] = toUint(f[1]) * 1024
		}
	}
	// Linux keeps files in spare memory and can empty it at any time, so this uses
	// MemAvailable (what can be used), not MemFree (what is completely empty).
	return Memory{
		Total:     kb["MemTotal:"],
		Used:      kb["MemTotal:"] - min(kb["MemAvailable:"], kb["MemTotal:"]),
		SwapTotal: kb["SwapTotal:"],
		SwapUsed:  kb["SwapTotal:"] - min(kb["SwapFree:"], kb["SwapTotal:"]),
	}
}

// Disk is one place to store files. The unit is bytes.
type Disk struct {
	Path string `json:"path"` // where it is mounted. / is the main disk
	Used uint64 `json:"used"`
	Free uint64 `json:"free"` // what a normal account can use
}

// readDisks finds the main disk and the disks that were added later.
func readDisks(mounts string) []Disk {
	paths := []string{"/"}
	devices := make(map[string]bool) // one disk can be mounted in several places
	for line := range strings.Lines(readText(mounts)) {
		f := strings.Fields(line) // device, mount point, type, ...
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") || strings.HasPrefix(f[0], "/dev/loop") {
			continue
		}
		if !devices[f[0]] && f[1] != "/" && !strings.HasPrefix(f[1], "/boot") {
			paths = append(paths, strings.ReplaceAll(f[1], `\040`, " "))
		}
		devices[f[0]] = true
	}

	disks := []Disk{}
	for _, path := range paths {
		var fs syscall.Statfs_t
		if err := syscall.Statfs(path, &fs); err != nil {
			continue
		}
		block := uint64(fs.Bsize)
		disks = append(disks, Disk{
			Path: path,
			Used: (fs.Blocks - fs.Bfree) * block,
			Free: uint64(fs.Bavail) * block,
		})
	}
	return disks
}

const (
	cpuSensor = "CPU"
	ssdSensor = "SSD"
)

// Sensor is one thermometer.
type Sensor struct {
	Name string  `json:"name"`
	Temp float64 `json:"temp"` // Celsius
}

// Hot tells if the part is so hot that it slows itself down or may break.
func (s Sensor) Hot() bool {
	return s.Name == cpuSensor && s.Temp >= 95 || s.Name == ssdSensor && s.Temp >= 80
}

// readSensors reads temperatures from /sys/class/hwmon.
// Every part has a folder. Its name is in "name", its temperature (1/1000 degrees) in "temp1_input".
func readSensors(dir string) []Sensor {
	sensors := []Sensor{}
	inputs, _ := filepath.Glob(filepath.Join(dir, "*", "temp*_input"))
	for _, input := range inputs {
		temp := readNumber(input) / 1000
		if temp <= 0 { // a part that is off cannot be read
			continue
		}
		chip := readText(filepath.Dir(input), "name")
		label := readText(strings.TrimSuffix(input, "_input") + "_label")
		if name := sensorName(chip, label); name != "" {
			sensors = append(sensors, Sensor{Name: name, Temp: temp})
		}
	}
	slices.SortStableFunc(sensors, func(a, b Sensor) int { return sensorOrder(a.Name) - sensorOrder(b.Name) })
	return sensors
}

// sensorName makes the name of a part easier to read. "" means that it is not shown.
func sensorName(chip, label string) string {
	switch {
	case chip == "coretemp" || chip == "k10temp": // Intel CPU, AMD CPU
		if strings.HasPrefix(label, "Package") || label == "Tctl" {
			return cpuSensor
		}
		return "" // there is one more for each core, but the whole CPU is enough
	case chip == "nvme":
		if label == "Composite" {
			return ssdSensor
		}
		return ""
	case strings.HasPrefix(chip, "iwlwifi"):
		return "Wi-Fi"
	case strings.HasPrefix(chip, "pch_"):
		return "Chipset"
	case chip == "acpitz":
		return "Board"
	case label != "":
		return chip + " " + label
	}
	return chip
}

func sensorOrder(name string) int {
	if i := slices.Index([]string{cpuSensor, ssdSensor}, name); i >= 0 {
		return i
	}
	return 2
}

// Battery is the battery of the laptop.
type Battery struct {
	Percent   float64 `json:"percent"`
	Status    string  `json:"status"`    // Charging, Discharging, Full, Not charging
	PluggedIn bool    `json:"pluggedIn"` // the charger is connected
	Health    float64 `json:"health"`    // how much it can still hold compared to a new one (%), 0 if unknown
	Hours     float64 `json:"hours"`     // time left when unplugged, 0 if unknown
}

// readBattery reads /sys/class/power_supply. Every battery and charger has a folder.
func readBattery(dir string) *Battery {
	var battery *Battery
	pluggedIn := false
	supplies, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, supply := range supplies {
		switch readText(supply, "type") {
		case "Mains", "USB":
			pluggedIn = pluggedIn || readText(supply, "online") == "1"
		case "Battery":
			if battery != nil || readText(supply, "scope") == "Device" { // the battery of something else, such as a wireless mouse
				continue
			}
			battery = &Battery{
				Percent: readNumber(supply, "capacity"),
				Status:  readText(supply, "status"),
			}
			// Some laptops report energy, others charge. The math is the same.
			unit, speed := "energy", "power_now"
			if readText(supply, "energy_full") == "" {
				unit, speed = "charge", "current_now"
			}
			if design := readNumber(supply, unit+"_full_design"); design > 0 {
				battery.Health = readNumber(supply, unit+"_full") / design * 100
			}
			if v := readNumber(supply, speed); v > 0 && battery.Status == "Discharging" {
				battery.Hours = readNumber(supply, unit+"_now") / v
			}
		}
	}
	if battery != nil {
		battery.PluggedIn = pluggedIn
	}
	return battery
}
