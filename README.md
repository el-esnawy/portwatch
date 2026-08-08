# portwatch

An interactive table of every port open on your Mac — what is listening, which
process owns it, how long it has been up, and what it is costing you. Arrow
keys to move, `c` to close.

```
portwatch 19 ports · TCP · sort port ↑                                    565 procs in 2.1ms
⚠ 171 processes owned by other users are hidden — run `sudo portwatch` to see every port
  PORT PROTO IP      PID PROCESS                USER      CPU%     MEM   UPTIME ADDRESS    COMMAND
  3000 TCP   6     46641 node                   esnawy      12   18.2M   42m00s *          node server.js
  5432 TCP   4       900 postgres               postgres   0.4     50M    3d00h 127.0.0.1  postgres -D /opt/…
  7000 TCP   4/6     658 ControlCenter          root        63     17M   10d00h *          ControlCenter
──────────────────────────────────────────────────────────────────────────────────────────
PROCESS node  pid 46641 · ppid 46640 · esnawy · 13 threads · started 15:10:51
LISTEN  TCP 6 port 3000 (dev server (node/rails)) · bound * · cpu 12% · rss 18.2M · up 42m00s
COMMAND /usr/local/bin/node server.js --port 3000
PATH    /usr/local/bin/node
↑↓ move · c close · d detail · s sort · / filter · u udp · r refresh · ? help · q quit
```

## Install

```bash
brew install el-esnawy/tap/portwatch
```

## Use

Run it:

```bash
portwatch
```

| key | does |
| --- | --- |
| `↑` `↓` / `k` `j` | move between rows |
| `pgup` `pgdn`, `g` `G` | page, jump to top or bottom |
| `c` | close the selected process — asks first, then SIGTERM, then SIGKILL |
| `d` / `enter` | toggle the detail panel |
| `s` / `S` | cycle sort (port, cpu, mem, uptime, name, pid) / reverse it |
| `/` | filter by port, process, user, address or command |
| `u` | include UDP binds as well as TCP listeners |
| `r` | refresh now |
| `?` | full key list |
| `q` | quit |

### Closing a port

Press `c` on the row you want gone. portwatch asks before it signals anything,
then sends `SIGTERM` and gives the process three seconds to exit cleanly before
escalating to `SIGKILL` — so a server gets its chance to release the port and
flush state. If the process is your own terminal or an ancestor of portwatch,
the prompt says so before you commit. `pid 1` is refused outright.

### Seeing everything

macOS only lets you inspect processes you own. Ports held by other users —
system daemons, another account's services — are counted in the warning bar but
not listed. To see all of them:

```bash
sudo portwatch
```

### Scripting

Piping implies one-shot mode, so `portwatch | grep …` does the obvious thing.

```bash
portwatch --list              # plain table, one shot
portwatch --json              # machine-readable, one object per endpoint
portwatch --udp               # include UDP
portwatch -f 3000             # start filtered
portwatch -s cpu              # sort by CPU
```

```bash
portwatch --json | jq -r '.[] | select(.port < 1024) | "\(.port)\t\(.name)"'
```

## Why it is fast

portwatch does not shell out to `lsof`. It reads socket state directly from
macOS `libproc` — `proc_listpids`, `proc_pidfdinfo(PROC_PIDFDSOCKETINFO)`,
`proc_pidinfo(PROC_PIDTASKALLINFO)` — and walks every process in parallel. A
full sweep of ~565 processes takes about **2 ms**, against roughly 300 ms for
the equivalent `lsof` invocation. That is what makes a 2-second refresh cheap
enough to leave running.

It also means the CPU column is a real instantaneous rate, computed from the
delta between samples, rather than `ps`-style average-since-launch.

## Build from source

Requires Go 1.24+ and the Xcode command line tools (for the macOS SDK headers).

```bash
git clone https://github.com/el-esnawy/portwatch
cd portwatch
go build ./cmd/portwatch
go test ./...
```

macOS only — the socket enumeration is `libproc`, which has no Linux
equivalent.

## Releasing

Tag and push; GitHub Actions runs GoReleaser, which builds both architectures,
publishes the release, and updates the formula in `el-esnawy/homebrew-tap`.

```bash
git tag v0.1.0
git push origin v0.1.0
```

This needs one secret on the repo, `HOMEBREW_TAP_GITHUB_TOKEN`: a
repo-scoped personal access token that can push to the tap. The workflow's
built-in `GITHUB_TOKEN` cannot write to another repository.

## License

MIT
