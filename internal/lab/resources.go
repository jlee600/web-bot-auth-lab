package lab

import (
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// SampleRSS measures the sum of replica RSS at half-second intervals.
func SampleRSS(replicas []*Replica) func() string {
	if len(replicas) == 0 {
		return func() string { return "" }
	}
	pids := make([]string, 0, len(replicas))
	for _, replica := range replicas {
		pids = append(pids, strconv.Itoa(replica.cmd.Process.Pid))
	}

	stop := make(chan struct{})
	result := make(chan string, 1)
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		var peak int
		for {
			peak = max(peak, combinedRSS(pids))
			select {
			case <-stop:
				if peak == 0 {
					result <- ""
					return
				}
				result <- strconv.Itoa(peak)
				return
			case <-ticker.C:
			}
		}
	}()
	return func() string {
		close(stop)
		return <-result
	}
}

func combinedRSS(pids []string) int {
	output, err := exec.Command("ps", "-o", "rss=", "-p", strings.Join(pids, ",")).Output()
	if err != nil {
		return 0
	}
	values := strings.Fields(string(output))
	if len(values) != len(pids) {
		return 0
	}
	var sum int
	for _, value := range values {
		kib, err := strconv.Atoi(value)
		if err != nil {
			return 0
		}
		sum += kib
	}
	return sum
}
