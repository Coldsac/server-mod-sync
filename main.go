package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

func main() {
	args := os.Args[1:]
	interactive := len(args) == 0
	if interactive {
		prompted, err := promptArgs(os.Stdin, os.Stdout)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		args = prompted
	}
	if err := run(args, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		if interactive {
			fmt.Fprintln(os.Stderr, "press Enter to close")
			_, _ = bufio.NewReader(os.Stdin).ReadBytes('\n')
		}
		os.Exit(1)
	}
}

type options struct {
	manifestPath  string
	server        string
	gamePath      string
	dryRun        bool
	noLaunch      bool
	launch        string
	launchCommand string
	ficsitBin     string
	stateDir      string
	apiEndpoint   string
}

func run(args []string, stdout, stderr io.Writer) error {
	opts, err := parseArgs(args, stderr)
	if err != nil {
		return err
	}
	return execute(context.Background(), opts, stdout, stderr)
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	fs := flag.NewFlagSet("server-mod-sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	manifestPath := fs.String("manifest", "", "pinned manifest JSON (mod reference and exact SemVer)")
	server := fs.String("server", "", "server IP or IP:port (UDP 7777 if the port is omitted); http(s) URL overrides the handshake")
	gamePath := fs.String("game", "", "Satisfactory install root (directory with FactoryGameSteam.exe or FactoryGameEGS.exe)")
	dryRun := fs.Bool("dry-run", false, "resolve and print the three groups; do not install or launch")
	noLaunch := fs.Bool("no-launch", false, "install, then exit without starting the game")
	launch := fs.String("launch", "auto", "how to start the game: auto, steam, epic, or exe")
	launchCommand := fs.String("launch-command", "", "command to start the game instead of -launch (no quoting)")
	ficsitBin := fs.String("ficsit", "", "ficsit-cli binary (default: the packed v0.7.1 Windows build, written to a temp folder)")
	stateDir := fs.String("state-dir", "", "directory for this launcher's ficsit-cli profile (default: ~/.local/share/server-mod-sync)")
	api := fs.String("api", apiEndpoint, "GraphQL endpoint (default https://api.ficsit.app/v2/query)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: server-mod-sync -server 203.0.113.10 -game /path/to/Satisfactory")
		fmt.Fprintln(stderr, "       server-mod-sync -manifest pinned.json -game /path/to/Satisfactory")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "With no arguments, asks for a server IP and the game folder.")
		fmt.Fprintln(stderr, "A bare IP uses the game port (UDP 7777 unless you add :port) and")
		fmt.Fprintln(stderr, "reads the SML ModList from the join handshake. An http(s) URL is")
		fmt.Fprintln(stderr, "an optional override. Resolves the list on api.ficsit.app, installs")
		fmt.Fprintln(stderr, "the Windows client target with ficsit-cli, then starts the game.")
		fmt.Fprintln(stderr)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if *manifestPath != "" && *server != "" {
		return options{}, fmt.Errorf("pass -server or -manifest, not both")
	}
	if *gamePath == "" || (*manifestPath == "" && *server == "") {
		fs.Usage()
		return options{}, fmt.Errorf("-game and either -server or -manifest are required")
	}
	return options{
		manifestPath:  *manifestPath,
		server:        *server,
		gamePath:      *gamePath,
		dryRun:        *dryRun,
		noLaunch:      *noLaunch,
		launch:        *launch,
		launchCommand: *launchCommand,
		ficsitBin:     *ficsitBin,
		stateDir:      *stateDir,
		apiEndpoint:   *api,
	}, nil
}

func execute(ctx context.Context, opts options, stdout, stderr io.Writer) error {
	var mods []manifestMod
	var err error
	if opts.server != "" {
		var listFrom string
		mods, listFrom, err = fetchManifest(ctx, opts.server)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "mod list: %s\n", listFrom)
	} else {
		mods, err = loadManifest(opts.manifestPath)
		if err != nil {
			return err
		}
	}
	game, err := inspectGame(opts.gamePath)
	if err != nil {
		return err
	}
	if !opts.dryRun {
		if err := refuseIfGameRunning(); err != nil {
			return err
		}
	}
	client := newAPIClient(opts.apiEndpoint)
	rows := make([]resolution, 0, len(mods))
	for _, mod := range mods {
		row, err := client.lookup(ctx, mod.ModReference, mod.Version)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	items, err := classify(rows, game.changelist)
	if err != nil {
		return err
	}
	notes := dependencyNotes(items)
	if note := smlNote(items); note != "" {
		notes = append(notes, note)
	}
	printReport(stdout, game, items, notes)
	if countAction(items, actionRefuse) > 0 {
		return fmt.Errorf("refused %d mod(s); not installing or launching", countAction(items, actionRefuse))
	}
	if opts.dryRun {
		fmt.Fprintln(stdout, "dry-run: not installing or launching")
		return nil
	}
	if err := refuseIfGameRunning(); err != nil {
		return err
	}
	bin, cleanup, err := findFicsit(opts.ficsitBin)
	if err != nil {
		return err
	}
	defer cleanup()
	state, err := opts.stateDirOrDefault()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(state, 0o755); err != nil {
		return fmt.Errorf("state dir: %w", err)
	}
	cli := ficsitCLI{
		bin:      bin,
		localDir: filepath.Join(state, "ficsit-local"),
		cacheDir: filepath.Join(state, "ficsit-cache"),
	}
	if err := cli.applyProfile(ctx, game, items, stdout, stderr); err != nil {
		return err
	}
	if opts.noLaunch {
		fmt.Fprintln(stdout, "installed. not launching (-no-launch)")
		return nil
	}
	if err := startGame(stdout, game, opts.launch, opts.launchCommand); err != nil {
		return fmt.Errorf("mods were installed, but the game did not start: %w", err)
	}
	return nil
}

func refuseIfGameRunning() error {
	name, err := gameRunning()
	if err != nil {
		return fmt.Errorf("could not check whether Satisfactory is running: %w", err)
	}
	if name != "" {
		return fmt.Errorf("Satisfactory is already running (%s). close it, then run this again. mods are not installed into a running game", name)
	}
	return nil
}

func (o options) stateDirOrDefault() (string, error) {
	if o.stateDir != "" {
		return o.stateDir, nil
	}
	switch runtime.GOOS {
	case "windows":
		appdata := os.Getenv("APPDATA")
		if appdata == "" {
			return "", fmt.Errorf("APPDATA is not set; pass -state-dir")
		}
		return filepath.Join(appdata, "server-mod-sync"), nil
	default:
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", "server-mod-sync"), nil
	}
}

func findFicsit(explicit string) (string, func(), error) {
	noop := func() {}
	if explicit != "" {
		if _, err := os.Stat(explicit); err != nil {
			return "", noop, fmt.Errorf("ficsit binary: %w", err)
		}
		return explicit, noop, nil
	}
	path, err := materializeFicsit()
	if err != nil {
		return "", noop, err
	}
	dir := filepath.Dir(path)
	return path, func() { _ = os.RemoveAll(dir) }, nil
}
