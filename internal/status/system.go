package status

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// readText는 파일 내용을 앞뒤 공백 없이 읽는다.
// 기기마다 없는 파일이 많다. 없으면 빈 문자열을 주고, 화면에서 그 항목을 뺀다.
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

// Host는 홈서버 기본 정보다.
type Host struct {
	Name   string  `json:"name"`
	OS     string  `json:"os"`
	Kernel string  `json:"kernel"`
	Uptime float64 `json:"uptime"` // 켜진 지 몇 초
}

func readHost(uptime float64) Host {
	name, _ := os.Hostname()
	h := Host{Name: name, Kernel: readText("/proc/sys/kernel/osrelease"), Uptime: uptime}
	for line := range strings.Lines(readText("/etc/os-release")) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			h.OS = strings.Trim(v, `"`)
		}
	}
	return h
}

// readUptime은 "93784.11 742118.93"에서 앞의 값(켜진 지 몇 초)을 읽는다.
func readUptime(path string) float64 {
	seconds, _, _ := strings.Cut(readText(path), " ")
	return toFloat(seconds)
}

// CPU는 CPU 상태다.
type CPU struct {
	Model   string     `json:"model"`
	Usage   float64    `json:"usage"`   // 전체 사용률 (%)
	Threads []float64  `json:"threads"` // 스레드마다 사용률 (%)
	GHz     float64    `json:"ghz"`     // 지금 속도. 모르면 0
	Load    [3]float64 `json:"load"`    // 1분, 5분, 15분 동안 평균 몇 개가 CPU를 쓰거나 기다렸는지
}

type cpuTime struct {
	busy, total uint64
}

// readCPUTimes는 /proc/stat에서 CPU가 켜진 뒤로 보낸 시간을 읽는다.
// 0번은 전체, 1번부터는 스레드 하나씩이다. i5-10210U는 코어 4개가 스레드를 2개씩 돌려서 8개다.
// 한 줄은 이렇게 생겼다.
//
//	cpu0  사용자 nice 커널 쉼 디스크대기 irq softirq steal ...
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
			if i != 3 && i != 4 { // 쉼과 디스크 대기를 뺀 나머지가 일한 시간이다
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
	// 스레드마다 속도가 달라서 평균을 낸다. 단위는 kHz다.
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

// Memory의 단위는 바이트다.
type Memory struct {
	Total     uint64 `json:"total"`
	Used      uint64 `json:"used"`
	SwapTotal uint64 `json:"swapTotal"` // 메모리가 모자랄 때 대신 쓰는 디스크 공간
	SwapUsed  uint64 `json:"swapUsed"`
}

// readMemory는 "MemTotal:  16252928 kB"처럼 생긴 줄들을 읽는다.
func readMemory(path string) Memory {
	kb := make(map[string]uint64)
	for line := range strings.Lines(readText(path)) {
		if f := strings.Fields(line); len(f) >= 2 {
			kb[f[0]] = toUint(f[1]) * 1024
		}
	}
	// 리눅스는 남는 메모리를 파일 보관에 쓴다. 그 메모리는 언제든 비울 수 있으므로
	// MemFree(완전히 빈 것)가 아니라 MemAvailable(쓸 수 있는 것)을 기준으로 한다.
	return Memory{
		Total:     kb["MemTotal:"],
		Used:      kb["MemTotal:"] - min(kb["MemAvailable:"], kb["MemTotal:"]),
		SwapTotal: kb["SwapTotal:"],
		SwapUsed:  kb["SwapTotal:"] - min(kb["SwapFree:"], kb["SwapTotal:"]),
	}
}

// Disk는 저장 공간 하나다. 단위는 바이트다.
type Disk struct {
	Path string `json:"path"` // 연결된 위치. /는 기본 디스크다
	Used uint64 `json:"used"`
	Free uint64 `json:"free"` // 일반 계정이 쓸 수 있는 만큼
}

// readDisks는 기본 디스크와, 나중에 연결한 디스크를 찾는다.
func readDisks(mounts string) []Disk {
	paths := []string{"/"}
	devices := make(map[string]bool) // 같은 디스크가 여러 위치에 연결되기도 한다
	for line := range strings.Lines(readText(mounts)) {
		f := strings.Fields(line) // 장치, 연결된 위치, 종류, ...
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

// Sensor는 온도계 하나다.
type Sensor struct {
	Name string  `json:"name"`
	Temp float64 `json:"temp"` // 섭씨
}

// readSensors는 /sys/class/hwmon에서 온도를 읽는다.
// 부품마다 폴더가 하나 있고, name에 부품 이름이, temp1_input에 온도(1/1000도)가 있다.
func readSensors(dir string) []Sensor {
	sensors := []Sensor{}
	inputs, _ := filepath.Glob(filepath.Join(dir, "*", "temp*_input"))
	for _, input := range inputs {
		temp := readNumber(input) / 1000
		if temp <= 0 { // 꺼진 부품은 읽을 수 없다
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

// sensorName은 부품 이름을 알아보기 쉽게 바꾼다. 보여 주지 않을 것은 빈 문자열이다.
func sensorName(chip, label string) string {
	switch {
	case chip == "coretemp" || chip == "k10temp": // 인텔 CPU, AMD CPU
		if strings.HasPrefix(label, "Package") || label == "Tctl" {
			return cpuSensor
		}
		return "" // 코어마다 하나씩 더 있는데, 전체 온도만 본다
	case chip == "nvme":
		if label == "Composite" {
			return ssdSensor
		}
		return ""
	case strings.HasPrefix(chip, "iwlwifi"):
		return "와이파이"
	case strings.HasPrefix(chip, "pch_"):
		return "칩셋"
	case chip == "acpitz":
		return "메인보드"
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

// Battery는 노트북 배터리다.
type Battery struct {
	Percent   float64 `json:"percent"`
	Status    string  `json:"status"`    // Charging, Discharging, Full, Not charging
	PluggedIn bool    `json:"pluggedIn"` // 전원이 꽂혀 있는지
	Health    float64 `json:"health"`    // 새것일 때와 비교한 최대 용량 (%). 모르면 0
	Hours     float64 `json:"hours"`     // 전원이 빠졌을 때 남은 시간. 모르면 0
}

// readBattery는 /sys/class/power_supply를 읽는다. 배터리와 충전기가 폴더 하나씩이다.
func readBattery(dir string) *Battery {
	var battery *Battery
	pluggedIn := false
	supplies, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, supply := range supplies {
		switch readText(supply, "type") {
		case "Mains", "USB":
			pluggedIn = pluggedIn || readText(supply, "online") == "1"
		case "Battery":
			if battery != nil || readText(supply, "scope") == "Device" { // 무선 마우스 같은 기기의 배터리
				continue
			}
			battery = &Battery{
				Percent: readNumber(supply, "capacity"),
				Status:  readText(supply, "status"),
			}
			// 노트북마다 에너지(energy)나 전하(charge) 중 하나로 알려 준다. 계산은 같다.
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
