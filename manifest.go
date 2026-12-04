package main

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// exactSemver is one SemVer, with no range operator. ficsit-cli treats a bare
// version as that single version; a caret or comparison would float.
var exactSemver = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-((?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*)(?:\.(?:0|[1-9]\d*|\d*[a-zA-Z-][0-9a-zA-Z-]*))*))?(?:\+([0-9a-zA-Z-]+(?:\.[0-9a-zA-Z-]+)*))?$`)

type manifest struct {
	Mods []manifestMod `json:"mods"`
}

type manifestMod struct {
	ModReference string `json:"mod_reference"`
	Version      string `json:"version"`
}

func loadManifest(path string) ([]manifestMod, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	mods, err := parseManifest(data)
	if err != nil {
		return nil, err
	}
	return mods, nil
}

// parseManifest accepts the pinned file this launcher writes
// ({"mods":[{"mod_reference","version"}]}) and the body SML puts in its
// join message ({"ModList":{"Reference":"1.2.3"}}). FactoryGame is rejected
// in the pinned file. In a ModList it is dropped, because SML always
// includes the game project and the design says to leave it out.
func parseManifest(data []byte) ([]manifestMod, error) {
	var file struct {
		Mods    []manifestMod     `json:"mods"`
		ModList map[string]string `json:"ModList"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	if len(file.Mods) > 0 && len(file.ModList) > 0 {
		return nil, fmt.Errorf("manifest has both mods and ModList; use one")
	}
	mods := file.Mods
	fromModList := false
	if len(mods) == 0 && len(file.ModList) > 0 {
		fromModList = true
		mods = make([]manifestMod, 0, len(file.ModList))
		for ref, version := range file.ModList {
			if strings.EqualFold(strings.TrimSpace(ref), "FactoryGame") {
				continue
			}
			mods = append(mods, manifestMod{ModReference: ref, Version: version})
		}
	}
	if len(mods) == 0 {
		return nil, fmt.Errorf("manifest has no mods")
	}
	seen := make(map[string]struct{}, len(mods))
	for i, mod := range mods {
		mod.ModReference = strings.TrimSpace(mod.ModReference)
		mod.Version = strings.TrimSpace(mod.Version)
		mods[i] = mod
		if mod.ModReference == "" {
			return nil, fmt.Errorf("manifest entry %d is missing mod_reference", i+1)
		}
		if strings.ContainsAny(mod.ModReference, " \t") {
			return nil, fmt.Errorf("mod reference %q contains whitespace", mod.ModReference)
		}
		if strings.EqualFold(mod.ModReference, "FactoryGame") {
			return nil, fmt.Errorf("manifest must not include the game project FactoryGame")
		}
		if !exactSemver.MatchString(mod.Version) {
			return nil, fmt.Errorf("%s %q is not an exact SemVer (ranges such as ^1.2.3 or >=1.2.3 are rejected)", mod.ModReference, mod.Version)
		}
		key := strings.ToLower(mod.ModReference)
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("manifest lists %s more than once", mod.ModReference)
		}
		seen[key] = struct{}{}
	}
	if fromModList {
		sortMods(mods)
	}
	return mods, nil
}

func sortMods(mods []manifestMod) {
	for i := 1; i < len(mods); i++ {
		j := i
		for j > 0 && strings.ToLower(mods[j].ModReference) < strings.ToLower(mods[j-1].ModReference) {
			mods[j], mods[j-1] = mods[j-1], mods[j]
			j--
		}
	}
}
