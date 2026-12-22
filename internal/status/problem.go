package status

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const failedInterval = 20 * time.Second // 실패한 서비스를 물어보는 간격

// Problem은 사람이 확인해야 할 일 하나다. 하나라도 있으면 화면에 주황색으로 보인다.
type Problem struct {
	Text    string `json:"text"`
	English string `json:"-"` // 노트북 화면용. 리눅스 콘솔에는 한글 글꼴이 없다
}

func findProblems(s *Status, failed []string) []Problem {
	problems := []Problem{}
	add := func(text, english string) { problems = append(problems, Problem{text, english}) }

	for _, name := range failed {
		add(name+" 서비스가 실패했어요", "service failed: "+name)
	}
	for _, sensor := range s.Sensors {
		if (sensor.Name == cpuSensor && sensor.Temp >= 95) || (sensor.Name == ssdSensor && sensor.Temp >= 80) {
			add(fmt.Sprintf("%s가 뜨거워요 (%.0f°C)", sensor.Name, sensor.Temp),
				fmt.Sprintf("%s is hot: %.0f°C", sensor.Name, sensor.Temp))
		}
	}
	if s.Memory.Used*10 > s.Memory.Total*9 { // 90%를 넘었을 때
		add("메모리가 거의 찼어요", "memory is almost full")
	}
	for _, disk := range s.Disks {
		if disk.Used*10 > (disk.Used+disk.Free)*9 {
			add("디스크가 거의 찼어요 ("+disk.Path+")", "disk is almost full: "+disk.Path)
		}
	}
	if s.Battery != nil && !s.Battery.PluggedIn {
		add("전원이 빠져 있어요", "running on battery")
	}
	return problems
}

// readFailedServices는 실행하다가 실패한 서비스를 systemd에게 물어본다.
// 직접 보려면 systemctl --failed 를 실행한다.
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

// parseFailedServices는 한 줄에서 서비스 이름만 고른다.
//
//	home_agent.service loaded failed failed 홈서버 에이전트
func parseFailedServices(out string) []string {
	var names []string
	for line := range strings.Lines(out) {
		if f := strings.Fields(line); len(f) > 0 {
			names = append(names, strings.TrimSuffix(f[0], ".service"))
		}
	}
	return names
}
