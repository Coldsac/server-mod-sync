package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
)

const profileName = "server-mod-sync"

type ficsitCLI struct {
	bin      string
	localDir string
	cacheDir string
}

// ficsit 0.7.1 (commit 608c169, the revision the design cites) can apply a
// profile whose version strings are exact SemVer, and on a client install it
// downloads only the Windows link. The profile-mod add command exists in the
// source tree but is not registered on the binary, so the profile is written
// as profiles.json, which is the file apply reads.
func (f ficsitCLI) applyProfile(ctx context.Context, game gameInstall, items []item, stdout, stderr io.Writer) error {
	if err := writeFicsitState(f.localDir, game, items); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "installing with ficsit-cli")
	cmd := exec.CommandContext(ctx, f.bin,
		"--pretty=false",
		"--local-dir", f.localDir,
		"--cache-dir", f.cacheDir,
		"apply", game.path,
	)
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ficsit apply: %w", err)
	}
	return nil
}

type ficsitProfileMod struct {
	Version string `json:"version"`
	Enabled bool   `json:"enabled"`
}

type ficsitProfile struct {
	Mods            map[string]ficsitProfileMod `json:"mods"`
	Name            string                      `json:"name"`
	RequiredTargets []string                    `json:"required_targets"`
}

type ficsitProfiles struct {
	Profiles        map[string]ficsitProfile `json:"profiles"`
	SelectedProfile string                   `json:"selected_profile"`
	Version         int                      `json:"version"`
}

type ficsitInstallation struct {
	Path    string `json:"path"`
	Profile string `json:"profile"`
	Vanilla bool   `json:"vanilla"`
}

type ficsitInstallations struct {
	SelectedInstallation string               `json:"selected_installation"`
	Installations        []ficsitInstallation `json:"installations"`
	Version              int                  `json:"version"`
}

func writeFicsitState(localDir string, game gameInstall, items []item) error {
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return fmt.Errorf("ficsit local dir: %w", err)
	}
	mods := map[string]ficsitProfileMod{}
	for _, it := range items {
		if it.action != actionInstall {
			continue
		}
		mods[it.reference] = ficsitProfileMod{Version: it.version, Enabled: true}
	}
	profiles := ficsitProfiles{
		Profiles: map[string]ficsitProfile{
			profileName: {
				Mods:            mods,
				Name:            profileName,
				RequiredTargets: []string{},
			},
		},
		SelectedProfile: profileName,
		Version:         0,
	}
	installs := ficsitInstallations{
		Installations: []ficsitInstallation{{
			Path:    game.path,
			Profile: profileName,
			Vanilla: false,
		}},
		Version: 0,
	}
	if err := writeJSON(filepath.Join(localDir, "profiles.json"), profiles); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(localDir, "installations.json"), installs); err != nil {
		return err
	}
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
