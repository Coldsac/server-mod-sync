package main

import (
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
)

// satisfactorySteamAppID is the public Steam app id for Satisfactory.
const satisfactorySteamAppID = "526870"

func startGame(stdout io.Writer, game gameInstall, mode, command string) error {
	if strings.TrimSpace(command) != "" {
		fields := strings.Fields(command)
		return spawn(stdout, fields[0], fields[1:], game.path)
	}
	if mode == "" || mode == "auto" {
		mode = game.launch
	}
	switch mode {
	case "steam":
		steam, err := exec.LookPath("steam")
		if err != nil {
			return fmt.Errorf("steam is not on PATH. pass -launch-command, or install the Steam client. on Windows you can also pass -launch exe")
		}
		return spawn(stdout, steam, []string{"-applaunch", satisfactorySteamAppID}, game.path)
	case "epic", "exe":
		return spawn(stdout, game.executable, nil, game.path)
	default:
		return fmt.Errorf("unknown -launch %q (use auto, steam, epic, or exe)", mode)
	}
}

func spawn(stdout io.Writer, bin string, args []string, dir string) error {
	cmd := exec.Command(bin, args...)
	cmd.Dir = dir
	cmd.Stdout = stdout
	cmd.Stderr = stdout
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", bin, err)
	}
	fmt.Fprintf(stdout, "started %s (pid %d)\n", strings.Join(append([]string{bin}, args...), " "), cmd.Process.Pid)
	if runtime.GOOS == "windows" {
		// The detached process outlives this launcher.
		_ = cmd.Process.Release()
	}
	return nil
}
