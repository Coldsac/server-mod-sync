package main

import (
	"fmt"
	"strings"
)

const (
	actionInstall = "install"
	actionSkip    = "skip"
	actionRefuse  = "refuse"
)

const windowsTarget = "Windows"

type item struct {
	reference    string
	version      string
	name         string
	action       string
	reason       string
	dependencies []modDep
}

func classify(rows []resolution, changelist int) ([]item, error) {
	game, err := parseSemver(fmt.Sprintf("%d", changelist))
	if err != nil {
		return nil, fmt.Errorf("game changelist %d: %w", changelist, err)
	}
	items := make([]item, 0, len(rows))
	for _, row := range rows {
		items = append(items, classifyOne(row, game, changelist))
	}
	return items, nil
}

func classifyOne(row resolution, game semver, changelist int) item {
	it := item{reference: row.reference, version: row.pinned, name: row.name}
	if !row.modFound {
		it.action = actionRefuse
		it.reason = "unknown mod"
		return it
	}
	if row.version == nil {
		it.action = actionRefuse
		it.reason = "unknown version"
		return it
	}
	got := row.version
	if got.Version != "" && got.Version != row.pinned {
		it.action = actionRefuse
		it.reason = fmt.Sprintf("API returned %s, not pinned %s", got.Version, row.pinned)
		return it
	}
	it.dependencies = got.Dependencies
	if !got.Approved {
		it.action = actionRefuse
		it.reason = "not approved"
		return it
	}
	link := windowsLink(got.Targets)
	if link == "" {
		it.action = actionSkip
		it.reason = "no Windows target"
		return it
	}
	if !linkIsAPI(link) {
		it.action = actionRefuse
		it.reason = "Windows download link is not on api.ficsit.app"
		return it
	}
	if !got.RequiredOnRemote && !strings.EqualFold(row.reference, "SML") {
		it.action = actionSkip
		it.reason = "required_on_remote is false"
		return it
	}
	ok, err := satisfies(got.GameVersion, game)
	if err != nil {
		it.action = actionRefuse
		it.reason = fmt.Sprintf("could not check game_version %q: %s", got.GameVersion, err)
		return it
	}
	if !ok {
		it.action = actionRefuse
		shown := got.GameVersion
		if shown == "" {
			shown = "(empty)"
		}
		it.reason = fmt.Sprintf("game build %d does not satisfy %s", changelist, shown)
		return it
	}
	it.action = actionInstall
	return it
}

func windowsLink(targets []modTarget) string {
	for _, target := range targets {
		if target.TargetName == windowsTarget && strings.TrimSpace(target.Link) != "" {
			return strings.TrimSpace(target.Link)
		}
	}
	return ""
}

// linkIsAPI accepts the relative /v1/version/.../Windows/download paths the API
// returns, and an absolute URL only when its host is api.ficsit.app.
func linkIsAPI(link string) bool {
	if strings.HasPrefix(link, "/v1/") {
		return true
	}
	lower := strings.ToLower(link)
	return strings.HasPrefix(lower, "https://api.ficsit.app/") || lower == "https://api.ficsit.app"
}

func smlNote(items []item) string {
	for _, it := range items {
		if !strings.EqualFold(it.reference, "SML") {
			continue
		}
		if it.action == actionInstall {
			return ""
		}
		return fmt.Sprintf("SML will not be installed (%s). a modded server rejects a client that does not have it", it.reason)
	}
	return "manifest has no SML entry. a modded server rejects a client that does not have it"
}

func countAction(items []item, action string) int {
	n := 0
	for _, it := range items {
		if it.action == action {
			n++
		}
	}
	return n
}

func dependencyNotes(items []item) []string {
	pinned := map[string]string{}
	skipped := map[string]bool{}
	for _, it := range items {
		switch it.action {
		case actionInstall:
			pinned[strings.ToLower(it.reference)] = it.version
		case actionSkip:
			skipped[strings.ToLower(it.reference)] = true
		}
	}
	var notes []string
	for _, it := range items {
		if it.action != actionInstall {
			continue
		}
		for _, dep := range it.dependencies {
			if dep.Optional || dep.ModReference == "" {
				continue
			}
			key := strings.ToLower(dep.ModReference)
			if version, ok := pinned[key]; ok {
				parsed, err := parseSemver(version)
				if err != nil {
					continue
				}
				match, err := satisfies(dep.Condition, parsed)
				if err != nil {
					notes = append(notes, fmt.Sprintf("%s %s depends on %s %q, and that range could not be checked (%s)", it.reference, it.version, dep.ModReference, dep.Condition, err))
					continue
				}
				if !match {
					notes = append(notes, fmt.Sprintf("%s %s depends on %s %s, but the manifest pins %s %s, which is outside that range", it.reference, it.version, dep.ModReference, dep.Condition, dep.ModReference, version))
				}
				continue
			}
			if skipped[key] {
				notes = append(notes, fmt.Sprintf("%s %s depends on %s %s, which was skipped. ficsit-cli can still install that dependency when the version has a Windows build", it.reference, it.version, dep.ModReference, dep.Condition))
				continue
			}
			notes = append(notes, fmt.Sprintf("%s %s depends on %s %s, which is not pinned in the manifest. ficsit-cli will resolve that range, and the result can drift from the server", it.reference, it.version, dep.ModReference, dep.Condition))
		}
	}
	return notes
}
