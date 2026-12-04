package main

import (
	"context"
	"strings"
	"testing"
)

func TestLiveAPIClassify(t *testing.T) {
	ctx := context.Background()
	client := newAPIClient(apiEndpoint)
	sml, err := client.lookup(ctx, "SML", "3.12.1")
	if err != nil {
		t.Fatal(err)
	}
	content, err := client.lookup(ctx, "ContentLib", "1.10.0")
	if err != nil {
		t.Fatal(err)
	}
	missingMod, err := client.lookup(ctx, "ThisModDoesNotExistXYZ", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	missingVersion, err := client.lookup(ctx, "ContentLib", "99.99.99")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []resolution{sml, content} {
		if !row.modFound || row.version == nil || !row.version.Approved || !row.version.RequiredOnRemote {
			t.Fatalf("%s: %+v", row.reference, row)
		}
		if windowsLink(row.version.Targets) == "" || !strings.Contains(windowsLink(row.version.Targets), "/Windows/download") {
			t.Fatalf("%s windows link: %+v", row.reference, row.version.Targets)
		}
		for _, target := range row.version.Targets {
			if target.TargetName == "Windows" && strings.Contains(target.Link, "LinuxServer") {
				t.Fatalf("windows target link points at a server archive: %s", target.Link)
			}
		}
	}
	if missingMod.modFound {
		t.Fatal("unknown mod was found")
	}
	if !missingVersion.modFound || missingVersion.version != nil {
		t.Fatalf("missing version: %+v", missingVersion)
	}
	items, err := classify([]resolution{sml, content, missingMod, missingVersion}, 520140)
	if err != nil {
		t.Fatal(err)
	}
	if items[0].action != actionInstall || items[1].action != actionInstall {
		t.Fatalf("expected both real mods to install at changelist 520140: %+v %+v", items[0], items[1])
	}
	if items[2].action != actionRefuse || items[2].reason != "unknown mod" {
		t.Fatalf("unknown mod: %+v", items[2])
	}
	if items[3].action != actionRefuse || items[3].reason != "unknown version" {
		t.Fatalf("unknown version: %+v", items[3])
	}
	low, err := classify([]resolution{sml, content}, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range low {
		if it.action != actionRefuse || !strings.Contains(it.reason, "does not satisfy") {
			t.Fatalf("old changelist should refuse %s: %+v", it.reference, it)
		}
	}
}
