//go:build !linux && !windows

package main

import (
	"fmt"
	"runtime"
)

func gameRunning() (string, error) {
	return "", fmt.Errorf("cannot tell whether Satisfactory is running on %s", runtime.GOOS)
}
