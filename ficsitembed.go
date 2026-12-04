package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	_ "embed"
)

// ficsitWindows is the official ficsit-cli v0.7.1 Windows amd64 binary
// (release asset ficsit_windows_amd64.exe). The launcher writes this to a
// temp folder and runs it. A second ficsit.exe beside the launcher is not used.
//
//go:embed ficsit_windows_amd64.exe
var ficsitWindows []byte

// SHA-256 of that release asset, from the copy packed into this program.
const ficsitWindowsSHA256 = "6f866485b301d6d595e24f335cef7b1c3d7e31a1c0b8a525834259cff93acc0e"

func materializeFicsit() (string, error) {
	sum := sha256.Sum256(ficsitWindows)
	if hex.EncodeToString(sum[:]) != ficsitWindowsSHA256 {
		return "", fmt.Errorf("packed ficsit-cli does not match the v0.7.1 windows amd64 checksum")
	}
	dir, err := os.MkdirTemp("", "server-mod-sync-")
	if err != nil {
		return "", fmt.Errorf("temp folder for ficsit-cli: %w", err)
	}
	path := filepath.Join(dir, "ficsit.exe")
	if err := os.WriteFile(path, ficsitWindows, 0o755); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("write ficsit-cli: %w", err)
	}
	return path, nil
}
