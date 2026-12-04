package main

import (
	"fmt"
	"io"
)

func printReport(w io.Writer, game gameInstall, items []item, notes []string) {
	fmt.Fprintf(w, "game: %s\n", game.path)
	fmt.Fprintf(w, "target: %s\n", game.target)
	fmt.Fprintf(w, "changelist: %d\n", game.changelist)
	fmt.Fprintf(w, "version file: %s\n", game.versionFile)
	fmt.Fprintln(w)
	printGroup(w, "install", items, actionInstall, false)
	printGroup(w, "skip (server-only)", items, actionSkip, true)
	printGroup(w, "refused", items, actionRefuse, true)
	if len(notes) > 0 {
		fmt.Fprintln(w, "notes:")
		for _, note := range notes {
			fmt.Fprintf(w, "  %s\n", note)
		}
		fmt.Fprintln(w)
	}
}

func printGroup(w io.Writer, title string, items []item, action string, withReason bool) {
	fmt.Fprintf(w, "%s:\n", title)
	n := 0
	for _, it := range items {
		if it.action != action {
			continue
		}
		n++
		if withReason {
			fmt.Fprintf(w, "  %s %s — %s\n", it.reference, it.version, it.reason)
			continue
		}
		fmt.Fprintf(w, "  %s %s\n", it.reference, it.version)
	}
	if n == 0 {
		fmt.Fprintln(w, "  (none)")
	}
	fmt.Fprintln(w)
}
