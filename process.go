package main

import (
	"encoding/csv"
	"fmt"
	"strings"
)

// gameProcessNames are the client processes. A dedicated server
// (FactoryServer) is not the game this launcher has to stay out of.
var gameProcessNames = []string{
	"FactoryGame.exe",
	"FactoryGameSteam.exe",
	"FactoryGameEGS.exe",
	"FactoryGame-Win64-Shipping.exe",
	"FactoryGameSteam-Win64-Shipping.exe",
	"FactoryGameEGS-Win64-Shipping.exe",
	"FactoryGame-Win64-Shipping",
	"FactoryGameSteam-Win64-Shipping",
	"FactoryGameEGS-Win64-Shipping",
}

func looksLikeGame(comm, cmdline string) bool {
	comm = strings.TrimSpace(comm)
	comm = strings.Trim(comm, "\x00")
	if commMatches(comm) || commMatches(processBase(comm)) {
		return true
	}
	for _, arg := range strings.Split(cmdline, "\x00") {
		if commMatches(processBase(strings.TrimSpace(arg))) {
			return true
		}
	}
	return false
}

func processBase(path string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}

func commMatches(name string) bool {
	if name == "" || name == "." {
		return false
	}
	for _, known := range gameProcessNames {
		if name == known {
			return true
		}
		// /proc comm is capped at 15 bytes.
		if len(name) >= 15 && strings.HasPrefix(known, name) {
			return true
		}
	}
	return false
}

func gameInTasklist(out string) (string, error) {
	reader := csv.NewReader(strings.NewReader(out))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return "", fmt.Errorf("parse tasklist: %w", err)
	}
	for _, record := range records {
		if len(record) == 0 {
			continue
		}
		image := strings.TrimSpace(record[0])
		if commMatches(image) {
			return image, nil
		}
	}
	return "", nil
}
