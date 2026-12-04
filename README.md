# server-mod-sync

A small launcher that runs **before** Satisfactory. The player types a server address. The launcher fetches that host's pinned mod list, asks the Satisfactory Mod Repository which of those exact versions the Windows client can install, installs that set with [ficsit-cli](https://github.com/satisfactorymodding/ficsit-cli), then starts the game. A local manifest file still works.

It does not install mods into a process that is already running. It does not copy mod files off the dedicated server. Mod zips are the ones ficsit-cli fetches from `https://api.ficsit.app`.

## What you need

- A Satisfactory **client** install (Steam or Epic). The install root is the directory that contains `FactoryGameSteam.exe` or `FactoryGameEGS.exe`, and `Engine/Binaries/Win64/FactoryGameSteam-Win64-Shipping.version` or the Epic equivalent. A dedicated-server directory is refused.
- The game closed. If `FactoryGame`, `FactoryGameSteam`, or `FactoryGameEGS` is running, the launcher exits before it calls ficsit-cli.
- On Windows, one file: `/cursor/stores/self/internal/server-mod-sync/dist/server-mod-sync.exe`. That PC does not need Go, and it does not need `ficsit.exe` next to the launcher. The official ficsit-cli is packed inside and written to a temp folder when an install starts.
- To build from source: Go 1.22 or newer. The Windows ficsit-cli binary is already in this folder as `ficsit_windows_amd64.exe` and is packed in by `go:embed`. `-ficsit` still selects a different binary, which is how the tests substitute a fake one.

People on Linux still install the **Windows** client target. That is the build Proton runs. `LinuxServer` and `WindowsServer` are dedicated-server archives and are not installed here.

## Build

```bash
cd /agent/server-mod-sync
go build -o server-mod-sync .
```

## Run on Windows

Copy `/cursor/stores/self/internal/server-mod-sync/dist/server-mod-sync.exe` by itself. One file is enough.

That exe contains the official ficsit-cli v0.7.1 asset `ficsit_windows_amd64.exe` from [the v0.7.1 release](https://github.com/satisfactorymodding/ficsit-cli/releases/tag/v0.7.1). When it is about to install, it writes that binary to a temp folder and runs it from there. It does not look for `ficsit.exe` beside itself. This launcher does not reimplement the download and extract step.

Double-click `server-mod-sync.exe`, or from a command prompt:

```bat
server-mod-sync.exe
```

It asks for the server address, then the Satisfactory folder. Example answers:

```text
203.0.113.10
C:\Program Files (x86)\Steam\steamapps\common\Satisfactory
```

The same thing without the prompts. The port is UDP 7777 when you leave it off. Add `:7778` only if the host moved the game port.

```bat
server-mod-sync.exe -server 203.0.113.10 -game "C:\Program Files (x86)\Steam\steamapps\common\Satisfactory"
```

`-dry-run` prints the three groups and does not install or start the game. `-no-launch` installs and leaves the game closed. Epic is `-launch epic`.

## How the IP lookup works

Type the server IP. The launcher opens UDP on that host, port 7777 unless you wrote a different port, and runs the join handshake far enough to read the mod list. It does not copy files off the server. An `http://` or `https://` URL is still accepted, and that is the only case that downloads a JSON file. A URL with no path uses `/server-mod-sync.json`.

The dedicated server's game port is Unreal. SML does not have its own socket. The sequence this program follows is the one in [`NetworkHandler.cpp`](https://github.com/satisfactorymodding/SatisfactoryModLoader/blob/0170e5feece4bebcb4baa2ec4806587300160285/Mods/SML/Source/SML/Private/Network/NetworkHandler.cpp) at commit `0170e5fe`:

1. Stateless connect: initial packet, server cookie challenge, cookie echoed back, ack. The header layout is the one commented on `StatelessConnectHandlerComponent` (magic, session id, client id, handshake bit, version bytes, packet type). The magic bits are `net.MagicHeader=0101101000101110` from the game [`DefaultEngine.ini`](https://github.com/satisfactorymodding/SatisfactoryModLoader/blob/0170e5feece4bebcb4baa2ec4806587300160285/Config/DefaultEngine.ini) in that same commit, with `net.VerifyMagicHeader=1`.
2. `NMT_Hello` (control message 0) on the control channel, with an empty encryption token so this step stays in the clear. `EncryptionToken` is what turns encryption on, and SML's hook runs on `NMT_Hello` before that.
3. The server answers `SML_HELLO` as `NMT_DebugText` (control message 17). SML only sends its queued mod message after the client answers `SML_HELLO`.
4. This program sends `SML_HELLO` and one `NMT_ModMessage` (id 40, the id SML registers) of type `SML` / `1` with an empty `{"ModList":{}}`.
5. The server's reply is `NMT_ModMessage` `SML` / `1` whose body is `{"ModList":{"SML":"3.12.1", ...}}`, including `FactoryGame`. That body is built in [`SMLNetworkManager.cpp`](https://github.com/satisfactorymodding/SatisfactoryModLoader/blob/0170e5feece4bebcb4baa2ec4806587300160285/Mods/SML/Source/SML/Private/Network/SMLNetworkManager.cpp). `FactoryGame` is dropped. Every other version has to be an exact SemVer.

That list is then resolved on `https://api.ficsit.app/v2/query`. Only the Windows client target is installed. Server-only rows are skipped. Unapproved, unknown, or game-build mismatches are refused. Downloads are the API links. ficsit-cli FTP and SFTP are not opened.

The same ini sets `EncryptionComponent=DTLSHandlerComponent` and `DTLS.PreSharedKeys=1`. The DTLS component is described as putting three bits in front of the game packet (encrypted, DTLS handshake, stop). This program sends those three bits as zero, meaning the packet is not encrypted yet. A server that will not read `NMT_Hello` until DTLS finishes will not return a list to this build. That was not observed against a live dedicated server. There was no dedicated server here to connect to.

## Run from source

Check the list without writing mods or starting the game:

```bash
./server-mod-sync \
  -manifest manifest.sample.json \
  -game "$HOME/.steam/steam/steamapps/common/Satisfactory" \
  -dry-run
```

Install, then start the Steam client (`steam -applaunch 526870`):

```bash
./server-mod-sync \
  -manifest manifest.sample.json \
  -game "$HOME/.steam/steam/steamapps/common/Satisfactory"
```

Install and leave the game closed:

```bash
./server-mod-sync -manifest manifest.sample.json -game /path/to/Satisfactory -no-launch
```

Epic, or a custom start command (the command is split on spaces, so paths with spaces should use `-launch exe` instead):

```bash
./server-mod-sync -manifest pinned.json -game /path/to/SatisfactoryEpic -launch epic
./server-mod-sync -manifest pinned.json -game /path/to/Satisfactory -launch-command "steam -applaunch 526870"
```

`-launch auto` (the default) uses Steam when the install has the Steam `.version` file, and starts `FactoryGameEGS.exe` when it has the Epic file.

The output is three groups:

- **install** — exact version, approved, Windows download on `api.ficsit.app`, and `game_version` accepts this install's changelist. SML is included even when `required_on_remote` is false.
- **skip (server-only)** — no Windows target, or `required_on_remote` is false (SML is not skipped for that flag).
- **refused** — unknown mod, unknown version, not approved, Windows link that is not on `api.ficsit.app`, or the local changelist is outside `game_version`.

Any refused mod stops the run before ficsit-cli is invoked, so nothing is written and the game is not started. Skipped mods are left out of the profile.

## Manifest

`manifest.sample.json` is a real pair that the API returned on 4 Dec 2026: SML `3.12.1` (`game_version` `>=520140`) and ContentLib `1.10.0` (`>=491125`, depends on SML `^3.12.0`). If your install's changelist is older, the launcher refuses those rows and does not install.

```json
{
  "mods": [
    {"mod_reference": "SML", "version": "3.12.1"},
    {"mod_reference": "ContentLib", "version": "1.10.0"}
  ]
}
```

Each entry is a mod reference plus one exact SemVer (`1.10.0`, or a pinned prerelease such as `1.0.0-pre.1`). Ranges (`^3.12.0`, `>=1.0.0`) are rejected. Do not include `FactoryGame`. The host is supposed to list every mod the client must have, including dependencies and SML, after those versions have already been resolved.

## What ficsit-cli does

This program does not unzip mods itself. A bare SemVer in a ficsit-cli profile is that one version, not "latest compatible". On apply, ficsit-cli reads the install's shipping `.version` file. The Steam and Epic client files select the `Windows` target, and it downloads that target's link from `https://api.ficsit.app`.

ficsit 0.7.1 (the release built from the commit the design cites) does not register `profile mod add`. The command is in the source tree and is not on the binary: `ficsit profile mod add` prints profile help and exits 0 without changing the profile. This launcher writes `profiles.json` in the shape that binary reads (mod reference, exact version, enabled) and then runs `ficsit apply` on the game path. That is the install step.

The profile is named `server-mod-sync` and lives under `~/.local/share/server-mod-sync` (or `%APPDATA%\server-mod-sync`, or `-state-dir`). That directory is separate from the profile store SMM and an interactive ficsit-cli already use. Apply still writes into this game's `FactoryGame/Mods`, and ficsit-cli removes previous mods in that folder that carry an `.smm` marker and are not in the new lockfile. It puts a plugin under `FactoryGame/Mods/GameFeatures` when the packed `.uplugin` has `GameFeature` set, and directly under `FactoryGame/Mods` otherwise. Mods copied in by hand, without that marker, are left in place. One of those with `RequiredOnRemote` still makes SML disconnect (`Server missing mods`).

## Tests

```bash
go test ./...
```

`TestLiveAPIClassify` calls `https://api.ficsit.app/v2/query`. The other tests use a local stand-in for that API and a fake `ficsit` binary.

## Gaps versus the design

- **`profile mod add` is not on the ficsit 0.7.1 binary.** The launcher writes the profile file and runs `ficsit apply`. See above.
- **ficsit-cli still solves dependencies.** Versions you pin stay at that SemVer. A required dependency that the manifest forgot is filled from the `condition` range at apply time, which can be a newer build than the server is running. A skipped mod that is also a dependency, and that has a Windows build, can be pulled back in by that solve. The launcher prints a note when it can see either case. It does not reimplement SMM's installer to prevent it.
- **`getSMLVersions` is deprecated** in the current API schema ("SML is now a mod"). SML `3.12.1` resolves through `getModByReference`, the same query as every other entry, which is also how ficsit-cli installs it.
- **`resolveModVersions` is not the query this uses.** The design names it, and says a bare `1.10.0` means that one version. On 4 Dec 2026 the live API returned an internal error for `resolveModVersions` of ContentLib `1.10.0` alone, and an empty version list when that filter was batched. `getModByReference` with `version(version:)` is an equality lookup in the API source and returned ContentLib `1.10.0` and SML `3.12.1`. Those fields (`approved`, `required_on_remote`, `game_version`, `targets`, `dependencies`) are the ones the design lists.
- **Profile replacement is only the `.smm` set.** Hand-installed mod folders are not removed.
- **No in-game download, and no server file copy.** The game handshake reads one JSON object out of `NMT_ModMessage`. Mod zips still come from `api.ficsit.app`. FTP and SFTP are not used.
- **DTLS may still sit in front of `NMT_Hello` on a live server.** The ini loads `DTLSHandlerComponent`. This client sends an empty encryption token and three zero DTLS bits. If the server ignores that and waits for a real DTLS handshake, the cookie exchange can succeed and the ModList still never arrives. That path was not run against a live dedicated server.
- **The bunch header is the UE control-channel layout (open, close, reliable, channel 0, packed bit count) as `FNetControlMessage` writes it.** A shipping 5.6 dedicated server can add header bits this build does not send. The local fake server uses the same encoder as the client, so it does not prove a real server will parse the packet.

## What was verified, and what was not

Verified on 4 Dec 2026:

- Unit tests for the manifest rules, the `>=` / exact / `^` range check, and the install / skip / refuse groups (including SML kept when `required_on_remote` is false, a LinuxServer-only mod skipped, an unapproved mod refused, and a non-API download link refused).
- A fake game directory: a server `.version` file is rejected; a Steam client file is accepted; a stand-in process named `FactoryGameSteam.exe` makes the launcher refuse to install.
- Against a fake ficsit binary: a refused mod never invokes it. An install run writes a profile containing only SML `3.12.1` and ContentLib `1.10.0` and calls `apply` on that game path.
- Live `https://api.ficsit.app/v2/query` for SML `3.12.1`, ContentLib `1.10.0` (Windows link present), an unknown reference, and ContentLib `99.99.99`. Changelist `520140` classifies the two real mods as install; changelist `100` refuses both.
- This binary, with `-no-launch` and the real `ficsit` 0.7.1, against a fake install root (a `.version` file with changelist 520140 and an empty `FactoryGameSteam.exe`, not a Satisfactory install). It wrote the pinned profile and `ficsit apply` downloaded `https://api.ficsit.app/v1/version/CzPqe1eeMDoBUw/Windows/download` for SML 3.12.1 and `https://api.ficsit.app/v1/version/FLVJUyAYe74Z3f/Windows/download` for ContentLib 1.10.0. The cache held only those two `*_Windows.zip` files. They were extracted to `FactoryGame/Mods/SML` and `FactoryGame/Mods/ContentLib`, each with `Binaries/Win64` and an `.smm` marker. A leftover folder that had an `.smm` marker was deleted. A folder with no marker was left in place. The lockfile also lists the LinuxServer and WindowsServer URLs; those archives were not downloaded. The game was not started.
- The same binary against changelist `100` refused both sample mods, exited 1, and did not call ficsit-cli. `-dry-run` printed the install list and did not write mods.
- A local UDP peer that speaks this program's handshake. It required the cookie exchange, `NMT_Hello`, `SML_HELLO` in both directions, then returned `{"ModList":{"FactoryGame":"1.0.0","ContentLib":"1.10.0","SML":"3.12.1"}}`. The client dropped `FactoryGame` and kept the two exact versions. That peer is not a Satisfactory dedicated server. It uses the same encoder as the client.
- `-server 127.0.0.1` (UDP 7777) against this machine, where nothing is listening. The process sent the stateless connect packet and exited 1 with `connection refused`. No mod list was returned. No public dedicated server was contacted.
- An `http://` URL is still an override. `-server http://127.0.0.1:8765` with `-dry-run` fetched `/server-mod-sync.json` and the live API classified SML `3.12.1` and ContentLib `1.10.0` as install, on the fake install root. It did not download zips or start the game.
- The packed ficsit-cli is written to a temp folder as `ficsit.exe`. The bytes match SHA-256 `6f866485b301d6d595e24f335cef7b1c3d7e31a1c0b8a525834259cff93acc0e`, the same file as `dist/ficsit.exe` (official v0.7.1 `ficsit_windows_amd64.exe`). The temp copy is removed when the launcher exits. `-ficsit` still points at another binary and does not unpack this one.
- `server-mod-sync.exe` is a PE32+ x86-64 console executable.

Not verified:

- No Satisfactory, Steam, or Epic install was present, so the game was never started and no mod was loaded by the game.
- No mod whose `.uplugin` sets `GameFeature` was installed, so `FactoryGame/Mods/GameFeatures` was not observed.
- Windows process detection (`tasklist`) was checked against a sample of its CSV output only.
- `server-mod-sync.exe` was not executed. This machine has no Windows install and no Wine. The cross-compile and the `file` output are what was checked.
- No live dedicated server returned a ModList. UDP 7777 on this machine refused the handshake. The fake peer that did return a list is in the unit test.
