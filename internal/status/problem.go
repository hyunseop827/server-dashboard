package status

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const failedInterval = 20 * time.Second // time between two questions about failed services

// findProblems lists what someone should look at. With at least one, the dashboard turns orange.
func findProblems(s *Status, failed []string) []string {
	problems := []string{}
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	for _, name := range failed {
		add("service failed: %s", name)
	}
	for _, sensor := range s.Sensors {
		if (sensor.Name == cpuSensor && sensor.Temp >= 95) || (sensor.Name == ssdSensor && sensor.Temp >= 80) {
			add("%s is hot: %.0f°C", sensor.Name, sensor.Temp)
		}
	}
	if s.Memory.Used*10 > s.Memory.Total*9 { // over 90%
		add("memory is almost full")
	}
	for _, disk := range s.Disks {
		if disk.Used*10 > (disk.Used+disk.Free)*9 {
			add("disk is almost full: %s", disk.Path)
		}
	}
	if s.Battery != nil && !s.Battery.PluggedIn {
		add("running on battery")
	}
	return problems
}

// readFailedServices asks systemd which services stopped with an error.
// To see them yourself, run systemctl --failed.
func readFailedServices() []string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "systemctl", "list-units",
		"--type=service", "--state=failed", "--plain", "--no-legend").Output()
	if err != nil {
		return nil
	}
	return parseFailedServices(string(out))
}

// parseFailedServices picks the name of the service from each line.
//
//	home_agent.service loaded failed failed Home agent
func parseFailedServices(out string) []string {
	var names []string
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) > 0 {
			names = append(names, strings.TrimSuffix(f[0], ".service"))
		}
	}
	return names
}
