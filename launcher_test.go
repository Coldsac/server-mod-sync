package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestManifestRejectsGameProjectAndRanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mods.json")
	cases := []struct {
		body string
		want string
	}{
		{`{"mods":[]}`, "no mods"},
		{`{"mods":[{"mod_reference":"FactoryGame","version":"1.0.0"}]}`, "FactoryGame"},
		{`{"mods":[{"mod_reference":"SML","version":"^3.12.1"}]}`, "exact SemVer"},
		{`{"mods":[{"mod_reference":"SML","version":">=3.12.1"}]}`, "exact SemVer"},
		{`{"mods":[{"mod_reference":"SML","version":"3.12.1"},{"mod_reference":"sml","version":"3.12.0"}]}`, "more than once"},
	}
	for _, tc := range cases {
		if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := loadManifest(path)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("body %s: got %v, want substring %q", tc.body, err, tc.want)
		}
	}
	good := `{"mods":[{"mod_reference":"SML","version":"3.12.1"},{"mod_reference":"ContentLib","version":"1.10.0-pre.1"}]}`
	if err := os.WriteFile(path, []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	mods, err := loadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[1].Version != "1.10.0-pre.1" {
		t.Fatalf("mods = %#v", mods)
	}
}

func TestConstraintMatchesGameBuildAndCaret(t *testing.T) {
	build, err := parseSemver("520140")
	if err != nil {
		t.Fatal(err)
	}
	older, err := parseSemver("491125")
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		constraint string
		version    semver
		want       bool
	}{
		{">=520140", build, true},
		{">=520140", older, false},
		{">=491125", older, true},
		{">=491125", build, true},
		{"^3.12.0", mustSemver(t, "3.12.1"), true},
		{"^3.12.0", mustSemver(t, "3.11.9"), false},
		{"^3.12.0", mustSemver(t, "4.0.0"), false},
		{"1.10.0", mustSemver(t, "1.10.0"), true},
		{"1.10.0", mustSemver(t, "1.10.1"), false},
		{"", build, true},
	}
	for _, tc := range checks {
		got, err := satisfies(tc.constraint, tc.version)
		if err != nil {
			t.Fatalf("%s: %v", tc.constraint, err)
		}
		if got != tc.want {
			t.Fatalf("satisfies(%q, %s) = %v, want %v", tc.constraint, tc.version.raw, got, tc.want)
		}
	}
}

func mustSemver(t *testing.T, raw string) semver {
	t.Helper()
	v, err := parseSemver(raw)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestClassifyGroups(t *testing.T) {
	rows := []resolution{
		{reference: "SML", pinned: "3.12.1", modFound: true, version: &modVersion{
			Version: "3.12.1", Approved: true, RequiredOnRemote: true, GameVersion: ">=520140",
			Targets: []modTarget{{TargetName: "Windows", Link: "/v1/version/sml/Windows/download"}},
		}},
		{reference: "ContentLib", pinned: "1.10.0", modFound: true, version: &modVersion{
			Version: "1.10.0", Approved: true, RequiredOnRemote: true, GameVersion: ">=491125",
			Targets: []modTarget{
				{TargetName: "LinuxServer", Link: "/v1/version/cl/LinuxServer/download"},
				{TargetName: "Windows", Link: "/v1/version/cl/Windows/download"},
			},
			Dependencies: []modDep{{ModReference: "SML", Condition: "^3.12.0", Optional: false}},
		}},
		{reference: "ServerOnly", pinned: "1.0.0", modFound: true, version: &modVersion{
			Version: "1.0.0", Approved: true, RequiredOnRemote: true, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "LinuxServer", Link: "/v1/version/so/LinuxServer/download"}},
		}},
		{reference: "ClientOptional", pinned: "2.0.0", modFound: true, version: &modVersion{
			Version: "2.0.0", Approved: true, RequiredOnRemote: false, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "Windows", Link: "/v1/version/co/Windows/download"}},
		}},
		{reference: "SMLExtra", pinned: "1.0.0", modFound: true, name: "not really", version: &modVersion{
			Version: "1.0.0", Approved: true, RequiredOnRemote: false, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "Windows", Link: "/v1/version/x/Windows/download"}},
		}},
		{reference: "Hidden", pinned: "1.0.0", modFound: true, version: &modVersion{
			Version: "1.0.0", Approved: false, RequiredOnRemote: true, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "Windows", Link: "/v1/version/h/Windows/download"}},
		}},
		{reference: "Nope", pinned: "1.0.0", modFound: false},
		{reference: "ContentLib", pinned: "99.0.0", modFound: true, version: nil},
		{reference: "OffHost", pinned: "1.0.0", modFound: true, version: &modVersion{
			Version: "1.0.0", Approved: true, RequiredOnRemote: true, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "Windows", Link: "https://evil.example/mod.zip"}},
		}},
	}
	// SMLExtra is not the reference SML, so required_on_remote false still skips.
	items, err := classify(rows, 520140)
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		ref    string
		action string
		reason string
	}{
		{"SML", actionInstall, ""},
		{"ContentLib", actionInstall, ""},
		{"ServerOnly", actionSkip, "no Windows target"},
		{"ClientOptional", actionSkip, "required_on_remote is false"},
		{"SMLExtra", actionSkip, "required_on_remote is false"},
		{"Hidden", actionRefuse, "not approved"},
		{"Nope", actionRefuse, "unknown mod"},
		{"ContentLib", actionRefuse, "unknown version"},
		{"OffHost", actionRefuse, "Windows download link is not on api.ficsit.app"},
	}
	if len(items) != len(want) {
		t.Fatalf("len %d", len(items))
	}
	for i, tc := range want {
		if items[i].reference != tc.ref || items[i].action != tc.action || items[i].reason != tc.reason {
			t.Fatalf("item %d = %+v, want %+v", i, items[i], tc)
		}
	}

	low, err := classify(rows[:2], 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range low {
		if it.action != actionRefuse || !strings.Contains(it.reason, "does not satisfy") {
			t.Fatalf("low changelist: %+v", it)
		}
	}

	// SML itself is installed even when required_on_remote is false.
	smlOptional, err := classify([]resolution{{
		reference: "SML", pinned: "3.12.1", modFound: true,
		version: &modVersion{
			Version: "3.12.1", Approved: true, RequiredOnRemote: false, GameVersion: ">=1",
			Targets: []modTarget{{TargetName: "Windows", Link: "/v1/version/sml/Windows/download"}},
		},
	}}, 520140)
	if err != nil {
		t.Fatal(err)
	}
	if smlOptional[0].action != actionInstall {
		t.Fatalf("SML with required_on_remote false: %+v", smlOptional[0])
	}
}

func TestInspectGameRejectsServerInstall(t *testing.T) {
	dir := fakeGame(t, "Engine/Binaries/Linux/FactoryServer-Linux-Shipping.version", 1, "")
	_, err := inspectGame(dir)
	if err == nil || !strings.Contains(err.Error(), "dedicated-server") {
		t.Fatal(err)
	}
}

func TestLooksLikeGameProcess(t *testing.T) {
	if !looksLikeGame("FactoryGameStea\n", "") {
		t.Fatal("truncated comm should match FactoryGameSteam")
	}
	cmd := strings.Join([]string{"/usr/bin/wine", `C:\Satisfactory\FactoryGameSteam.exe`}, "\x00")
	if !looksLikeGame("wine", cmd) {
		t.Fatal("cmdline exe should match")
	}
	if looksLikeGame("FactoryServer.exe", "") {
		t.Fatal("dedicated server is not the client")
	}
	name, err := gameInTasklist("\"notepad.exe\",\"1\",\"Console\",\"1\",\"1 K\"\r\n\"FactoryGameEGS.exe\",\"2\",\"Console\",\"1\",\"1 K\"\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if name != "FactoryGameEGS.exe" {
		t.Fatalf("tasklist name %q", name)
	}
}

func TestGameRunningSeesRenamedProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", "-c", `exec -a FactoryGameSteam.exe sleep 30`)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill() }()
	deadline := time.Now().Add(2 * time.Second)
	var found string
	for time.Now().Before(deadline) {
		name, err := gameRunning()
		if err != nil {
			t.Fatal(err)
		}
		if name != "" {
			found = name
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if found == "" {
		t.Fatal("did not see the stand-in game process")
	}
}

func TestDryRunAndInstallUseOnlyWindowsMods(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Variables struct {
				ModReference string `json:"modReference"`
				Version      string `json:"version"`
			} `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		type body struct {
			Data struct {
				Mod any `json:"getModByReference"`
			} `json:"data"`
			Errors []map[string]string `json:"errors,omitempty"`
		}
		var resp body
		switch req.Variables.ModReference + "@" + req.Variables.Version {
		case "SML@3.12.1":
			resp.Data.Mod = versionPayload("SML", "Satisfactory Mod Loader", "3.12.1", true, true, ">=520140",
				[]modTarget{{TargetName: "Windows", Link: "/v1/version/sml/Windows/download"}, {TargetName: "LinuxServer", Link: "/v1/version/sml/LinuxServer/download"}},
				nil)
		case "ContentLib@1.10.0":
			resp.Data.Mod = versionPayload("ContentLib", "ContentLib", "1.10.0", true, true, ">=491125",
				[]modTarget{{TargetName: "Windows", Link: "/v1/version/cl/Windows/download"}},
				[]modDep{{ModReference: "SML", Condition: "^3.12.0", Optional: false}})
		case "ServerOnly@1.0.0":
			resp.Data.Mod = versionPayload("ServerOnly", "ServerOnly", "1.0.0", true, true, ">=1",
				[]modTarget{{TargetName: "LinuxServer", Link: "/v1/version/so/LinuxServer/download"}},
				nil)
		case "Missing@1.0.0":
			resp.Errors = []map[string]string{{"message": "ent: mod not found"}}
		default:
			t.Errorf("unexpected query %s@%s", req.Variables.ModReference, req.Variables.Version)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer api.Close()

	game := fakeGame(t, "Engine/Binaries/Win64/FactoryGameSteam-Win64-Shipping.version", 520140, "FactoryGameSteam.exe")
	manifest := filepath.Join(t.TempDir(), "mods.json")
	writeFile(t, manifest, `{
	  "mods": [
	    {"mod_reference": "SML", "version": "3.12.1"},
	    {"mod_reference": "ContentLib", "version": "1.10.0"},
	    {"mod_reference": "ServerOnly", "version": "1.0.0"}
	  ]
	}`)

	var dry strings.Builder
	err := execute(context.Background(), options{
		manifestPath: manifest,
		gamePath:     game,
		dryRun:       true,
		apiEndpoint:  api.URL,
	}, &dry, &dry)
	if err != nil {
		t.Fatal(err)
	}
	text := dry.String()
	for _, want := range []string{"SML 3.12.1", "ContentLib 1.10.0", "ServerOnly 1.0.0 — no Windows target", "dry-run"} {
		if !strings.Contains(text, want) {
			t.Fatalf("dry-run output missing %q:\n%s", want, text)
		}
	}

	state := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "ficsit.log")
	script := filepath.Join(t.TempDir(), "ficsit")
	writeFile(t, script, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \""+logPath+"\"\nexit 0\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err = execute(context.Background(), options{
		manifestPath: manifest,
		gamePath:     game,
		noLaunch:     true,
		ficsitBin:    script,
		stateDir:     state,
		apiEndpoint:  api.URL,
	}, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	commands := string(log)
	if !strings.Contains(commands, "apply "+game) {
		t.Fatalf("ficsit was not asked to apply %s:\n%s", game, commands)
	}
	if strings.Contains(commands, "profile mod") || strings.Contains(commands, "ServerOnly") {
		t.Fatalf("unexpected ficsit invocation:\n%s", commands)
	}
	profileRaw, err := os.ReadFile(filepath.Join(state, "ficsit-local", "profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(profileRaw), `"SML"`) || !strings.Contains(string(profileRaw), `"3.12.1"`) || !strings.Contains(string(profileRaw), `"ContentLib"`) || !strings.Contains(string(profileRaw), `"1.10.0"`) {
		t.Fatalf("profile missing pins:\n%s", profileRaw)
	}
	if strings.Contains(string(profileRaw), "ServerOnly") {
		t.Fatalf("server-only mod was pinned:\n%s", profileRaw)
	}
	if !strings.Contains(out.String(), "not launching") {
		t.Fatalf("output:\n%s", out.String())
	}
}

func TestRefuseStopsBeforeFicsit(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errors":[{"message":"ent: mod not found"}],"data":{"getModByReference":null}}`))
	}))
	defer api.Close()
	game := fakeGame(t, "Engine/Binaries/Win64/FactoryGameEGS-Win64-Shipping.version", 520140, "FactoryGameEGS.exe")
	manifest := filepath.Join(t.TempDir(), "mods.json")
	writeFile(t, manifest, `{"mods":[{"mod_reference":"Nope","version":"1.0.0"}]}`)
	logPath := filepath.Join(t.TempDir(), "ficsit.log")
	script := filepath.Join(t.TempDir(), "ficsit")
	writeFile(t, script, "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \""+logPath+"\"\nexit 0\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	err := execute(context.Background(), options{
		manifestPath: manifest,
		gamePath:     game,
		noLaunch:     true,
		ficsitBin:    script,
		stateDir:     t.TempDir(),
		apiEndpoint:  api.URL,
	}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Nope 1.0.0 — unknown mod") {
		t.Fatalf("output:\n%s", out.String())
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("ficsit was invoked, stat err %v", err)
	}
}

func versionPayload(ref, name, version string, approved, remote bool, gameVersion string, targets []modTarget, deps []modDep) map[string]any {
	return map[string]any{
		"mod_reference": ref,
		"name":          name,
		"version": map[string]any{
			"version":            version,
			"approved":           approved,
			"required_on_remote": remote,
			"game_version":       gameVersion,
			"targets":            targets,
			"dependencies":       deps,
		},
	}
}

func fakeGame(t *testing.T, versionRel string, changelist int, exe string) string {
	t.Helper()
	dir := t.TempDir()
	body, err := json.Marshal(map[string]int{"Changelist": changelist})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, filepath.FromSlash(versionRel)), string(body))
	if exe != "" {
		writeFile(t, filepath.Join(dir, exe), "")
	}
	return dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
