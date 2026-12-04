//go:build linux

package main

import (
	"fmt"
	"os"
	"strings"
)

func gameRunning() (string, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return "", fmt.Errorf("read /proc: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid := entry.Name()
		if pid == "" || pid[0] < '0' || pid[0] > '9' {
			continue
		}
		comm, _ := os.ReadFile("/proc/" + pid + "/comm")
		cmdline, _ := os.ReadFile("/proc/" + pid + "/cmdline")
		if looksLikeGame(string(comm), string(cmdline)) {
			name := strings.TrimSpace(string(comm))
			if name == "" {
				name = "pid " + pid
			}
			return name, nil
		}
	}
	return "", nil
}
