//go:build windows

package main

import (
	"fmt"
	"os/exec"
)

func gameRunning() (string, error) {
	cmd := exec.Command("tasklist", "/FO", "CSV", "/NH")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("tasklist: %w", err)
	}
	return gameInTasklist(string(out))
}
