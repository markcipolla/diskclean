# diskclean

Interactive disk cleanup TUI for Docker, Dokploy and Ubuntu servers. Built with
[Bubble Tea](https://github.com/charmbracelet/bubbletea).

Shows a live before/after bar chart of disk usage, an animated list of cleanup
steps, and a rolling log of the commands as they run.

## Install

### Homebrew (Linux and macOS)

```sh
brew install markcipolla/tap/diskclean
```

If you haven't tapped the repository before, Homebrew will tap it automatically.
Linuxbrew works fine on Ubuntu — see https://docs.brew.sh/Homebrew-on-Linux if
you don't already have `brew` installed.

### Download a release binary

Grab the latest tarball for your platform from
https://github.com/markcipolla/diskclean/releases and drop the `diskclean`
binary in your `PATH` (e.g. `/usr/local/bin`).

### From source

```sh
go install github.com/markcipolla/diskclean@latest
```

## Usage

```sh
# Preview the UI with fake tasks (no changes made)
diskclean --demo

# Real run — needs root for system-level cleanup
sudo diskclean
```

Tasks that need root or a specific binary (docker, apt-get, journalctl, snap,
etc.) are skipped automatically with a reason shown next to them, so the same
binary is safe to run on any host.

## What it does

Mirrors the Dokploy / Docker / Ubuntu cleanup steps:

- Docker: prune stopped containers, dangling images, networks, build cache,
  unattached volumes, and truncate `*-json.log` files over 50 MB.
- Dokploy: remove `/etc/dokploy/logs` older than 7 days, truncate Traefik
  logs over 100 MB.
- APT: `apt-get clean` and `apt-get autoremove --purge`.
- systemd-journal: vacuum to 200 MB and drop entries older than 7 days.
- `/var/log`: truncate `*.log` over 100 MB, remove rotated `.gz` / `.1` /
  `.old` older than 7 days.
- `/tmp`: remove files older than 3 days.
- Snap: remove disabled revisions.

## Releasing

Tag and push; GoReleaser builds Linux + macOS binaries and updates the
Homebrew formula in the tap repository.

```sh
git tag v0.1.0
git push origin v0.1.0
```

Requires two GitHub secrets:

- `GITHUB_TOKEN` — provided automatically by Actions.
- `HOMEBREW_TAP_GITHUB_TOKEN` — a personal access token with `repo` scope
  that can push to `markcipolla/homebrew-tap`.

To try a release locally without publishing:

```sh
goreleaser release --snapshot --clean
```
