package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// clientPlatforms is the shipping .version list from ficsit-cli cli/platforms.go,
// in the same order. The first file that exists wins. Steam and Epic client
// files map to Windows. Server files do not.
var clientPlatforms = []struct {
	versionPath string
	target      string
	launch      string
}{
	{filepath.Join("Engine", "Binaries", "Linux", "UnrealServer-Linux-Shipping.version"), "LinuxServer", ""},
	{filepath.Join("Engine", "Binaries", "Win64", "UnrealServer-Win64-Shipping.version"), "WindowsServer", ""},
	{filepath.Join("Engine", "Binaries", "Win64", "FactoryGame-Win64-Shipping.version"), "Windows", "steam"},
	{filepath.Join("Engine", "Binaries", "Linux", "FactoryServer-Linux-Shipping.version"), "LinuxServer", ""},
	{filepath.Join("Engine", "Binaries", "Win64", "FactoryServer-Win64-Shipping.version"), "WindowsServer", ""},
	{filepath.Join("Engine", "Binaries", "Win64", "FactoryGameSteam-Win64-Shipping.version"), "Windows", "steam"},
	{filepath.Join("Engine", "Binaries", "Win64", "FactoryGameEGS-Win64-Shipping.version"), "Windows", "epic"},
}

var clientExecutables = []string{
	"FactoryGameSteam.exe",
	"FactoryGameEGS.exe",
	"FactoryGame.exe",
}

type gameInstall struct {
	path        string
	target      string
	launch      string
	versionFile string
	changelist  int
	executable  string
}

type versionFile struct {
	Changelist int `json:"Changelist"`
}

func inspectGame(path string) (gameInstall, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return gameInstall{}, fmt.Errorf("game path: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return gameInstall{}, fmt.Errorf("game path: %w", err)
	}
	if !info.IsDir() {
		return gameInstall{}, fmt.Errorf("game path %s is not a directory", abs)
	}
	var found *struct {
		versionPath string
		target      string
		launch      string
	}
	for i := range clientPlatforms {
		p := clientPlatforms[i]
		full := filepath.Join(abs, p.versionPath)
		if _, err := os.Stat(full); err == nil {
			found = &struct {
				versionPath string
				target      string
				launch      string
			}{p.versionPath, p.target, p.launch}
			break
		}
	}
	if found == nil {
		return gameInstall{}, fmt.Errorf("no shipping .version file under %s. -game must be the install root, the directory that contains FactoryGameSteam.exe or FactoryGameEGS.exe", abs)
	}
	if found.target != windowsTarget {
		return gameInstall{}, fmt.Errorf("%s is a dedicated-server install (target %s). this launcher only installs the Windows client target", abs, found.target)
	}
	data, err := os.ReadFile(filepath.Join(abs, found.versionPath))
	if err != nil {
		return gameInstall{}, fmt.Errorf("read version file: %w", err)
	}
	var parsed versionFile
	if err := json.Unmarshal(data, &parsed); err != nil {
		return gameInstall{}, fmt.Errorf("parse version file: %w", err)
	}
	if parsed.Changelist <= 0 {
		return gameInstall{}, fmt.Errorf("version file %s has no Changelist", found.versionPath)
	}
	exe := ""
	for _, name := range clientExecutables {
		full := filepath.Join(abs, name)
		if st, err := os.Stat(full); err == nil && !st.IsDir() {
			exe = full
			break
		}
	}
	if exe == "" {
		return gameInstall{}, fmt.Errorf("no client executable in %s (looked for %s)", abs, strings.Join(clientExecutables, ", "))
	}
	return gameInstall{
		path:        abs,
		target:      found.target,
		launch:      found.launch,
		versionFile: found.versionPath,
		changelist:  parsed.Changelist,
		executable:  exe,
	}, nil
}
