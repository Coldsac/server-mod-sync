package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestManifestURL(t *testing.T) {
	cases := []struct {
		in, want, err string
	}{
		{"http://203.0.113.10:8080/pinned.json", "http://203.0.113.10:8080/pinned.json", ""},
		{"https://example.test/list.json", "https://example.test/list.json", ""},
		{"http://203.0.113.10", "http://203.0.113.10/server-mod-sync.json", ""},
		{"ftp://203.0.113.10/mods", "", "http or https"},
		{"", "", "empty"},
	}
	for _, tc := range cases {
		got, err := manifestURL(tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("%q: got %q err %v, want error containing %q", tc.in, got, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Fatalf("%q: got %q err %v, want %q", tc.in, got, err, tc.want)
		}
	}
}

func TestParseModListDropsFactoryGame(t *testing.T) {
	mods, err := parseManifest([]byte(`{"ModList":{"FactoryGame":"1.0.0","SML":"3.12.1","ContentLib":"1.10.0"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[0].ModReference != "ContentLib" || mods[1].ModReference != "SML" {
		t.Fatalf("%+v", mods)
	}
}

func TestFetchServerManifestSkipsServerOnly(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/server-mod-sync.json", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"mods":[
			{"mod_reference":"SML","version":"3.12.1"},
			{"mod_reference":"ContentLib","version":"1.10.0"},
			{"mod_reference":"ServerOnly","version":"1.0.0"}
		]}`))
	})
	list := httptest.NewServer(mux)
	defer list.Close()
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
		}
		var resp body
		switch req.Variables.ModReference + "@" + req.Variables.Version {
		case "SML@3.12.1":
			resp.Data.Mod = versionPayload("SML", "SML", "3.12.1", true, true, ">=520140",
				[]modTarget{{TargetName: "Windows", Link: "/v1/version/sml/Windows/download"}}, nil)
		case "ContentLib@1.10.0":
			resp.Data.Mod = versionPayload("ContentLib", "ContentLib", "1.10.0", true, true, ">=491125",
				[]modTarget{{TargetName: "Windows", Link: "/v1/version/cl/Windows/download"}}, nil)
		case "ServerOnly@1.0.0":
			resp.Data.Mod = versionPayload("ServerOnly", "ServerOnly", "1.0.0", true, true, ">=1",
				[]modTarget{{TargetName: "LinuxServer", Link: "/v1/version/so/LinuxServer/download"}}, nil)
		default:
			t.Errorf("unexpected %s@%s", req.Variables.ModReference, req.Variables.Version)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer api.Close()

	game := fakeGame(t, "Engine/Binaries/Win64/FactoryGameSteam-Win64-Shipping.version", 520140, "FactoryGameSteam.exe")
	var out strings.Builder
	err := execute(context.Background(), options{
		server:      list.URL,
		gamePath:    game,
		dryRun:      true,
		apiEndpoint: api.URL,
	}, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{
		"mod list: " + list.URL + "/server-mod-sync.json",
		"SML 3.12.1",
		"ContentLib 1.10.0",
		"ServerOnly 1.0.0 — no Windows target",
		"dry-run",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q:\n%s", want, text)
		}
	}
}

func TestPromptArgs(t *testing.T) {
	args, err := promptArgs(strings.NewReader("203.0.113.10:8080\nC:\\Games\\Satisfactory\n"), ioDiscard())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(args, "\n") != "-server\n203.0.113.10:8080\n-game\nC:\\Games\\Satisfactory" {
		t.Fatalf("%q", args)
	}
}

func TestPackedFicsit(t *testing.T) {
	path, cleanup, err := findFicsit("")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !strings.HasSuffix(path, "ficsit.exe") {
		t.Fatalf("path %s", path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(ficsitWindows) || string(got[:2]) != "MZ" {
		t.Fatalf("temp copy is %d bytes, header %q", len(got), got[:2])
	}
	sum := sha256.Sum256(got)
	if hex.EncodeToString(sum[:]) != ficsitWindowsSHA256 {
		t.Fatalf("checksum %x", sum)
	}
	if _, cleanup2, err := findFicsit(path); err != nil || cleanup2 == nil {
		t.Fatal(err)
	}
}

func ioDiscard() *strings.Builder { return &strings.Builder{} }
