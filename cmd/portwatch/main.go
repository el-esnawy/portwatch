//go:build darwin

// Command portwatch shows which processes are holding which ports, and lets
// you close them.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/el-esnawy/portwatch/internal/ports"
	"github.com/el-esnawy/portwatch/internal/ui"
)

// version is overwritten at build time via -ldflags.
var version = "dev"

const usage = `portwatch — see what is listening on your Mac, and close it.

Usage:
  portwatch [flags]

Interactive keys:
  ↑ ↓ / j k    move          c    close the selected process
  d / enter    detail panel  s    cycle sort   S  reverse
  /            filter        u    include UDP  r  refresh
  ?            all keys      q    quit

Flags:
  -u, --udp             include UDP binds as well as TCP listeners
  -f, --filter string   start with a filter applied
  -s, --sort string     sort by port, cpu, mem, uptime, name or pid (default "port")
  -i, --interval dur    refresh interval (default 2s)
      --grace dur       time a process gets to exit after SIGTERM before SIGKILL (default 3s)
  -l, --list            print a one-shot table and exit
      --json            print one-shot JSON and exit
  -v, --version         print the version and exit
  -h, --help            show this help

Processes owned by other users are only visible when portwatch runs under sudo.
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "portwatch:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		udp         bool
		filter      string
		sortName    string
		interval    time.Duration
		grace       time.Duration
		listMode    bool
		jsonMode    bool
		showVersion bool
	)

	fs := flag.NewFlagSet("portwatch", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { fmt.Fprint(os.Stderr, usage) }

	bindBool(fs, &udp, "udp", "u", false, "include UDP binds")
	bindString(fs, &filter, "filter", "f", "", "start with a filter applied")
	bindString(fs, &sortName, "sort", "s", "port", "sort column")
	bindDuration(fs, &interval, "interval", "i", 2*time.Second, "refresh interval")
	fs.DurationVar(&grace, "grace", ports.DefaultGrace, "SIGTERM grace period")
	bindBool(fs, &listMode, "list", "l", false, "print once and exit")
	fs.BoolVar(&jsonMode, "json", false, "print JSON and exit")
	bindBool(fs, &showVersion, "version", "v", false, "print version")

	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}

	if showVersion {
		fmt.Printf("portwatch %s\n", version)
		return nil
	}

	sortKey, err := parseSort(sortName)
	if err != nil {
		return err
	}

	// Piping to another tool implies the one-shot table; nobody wants an
	// alt-screen TUI in the middle of a pipeline.
	if !jsonMode && !listMode && !isTerminal(os.Stdout) {
		listMode = true
	}

	if jsonMode || listMode {
		return oneShot(udp, filter, sortKey, jsonMode)
	}

	return ui.Run(ui.Options{
		Interval:   interval,
		Grace:      grace,
		IncludeUDP: udp,
		Filter:     filter,
	})
}

// oneShot collects twice, briefly apart, so the CPU column reflects current
// activity rather than the process's lifetime average.
func oneShot(udp bool, filter string, sortKey ports.SortKey, asJSON bool) error {
	c := ports.NewCollector()
	if _, _, err := c.Collect(udp); err != nil {
		return err
	}
	time.Sleep(300 * time.Millisecond)

	rows, stats, err := c.Collect(udp)
	if err != nil {
		return err
	}

	rows = ports.Filter(rows, filter)
	ports.SortRows(rows, sortKey, sortKeyDesc(sortKey))

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if rows == nil {
			rows = []ports.Row{}
		}
		return enc.Encode(rows)
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "PORT\tPROTO\tIP\tPID\tPROCESS\tUSER\tCPU%\tMEM\tUPTIME\tADDRESS\tCOMMAND")
	for _, r := range rows {
		fmt.Fprintf(w, "%d\t%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			r.Port, r.Proto, r.Families, r.PID, r.Name, r.User,
			ports.FormatCPU(r.CPU), ports.FormatBytes(r.RSS),
			ports.FormatDuration(r.Uptime), r.Addr, ports.Truncate(r.Command, 80))
	}
	if err := w.Flush(); err != nil {
		return err
	}

	if stats.Partial() && !stats.Root {
		fmt.Fprintf(os.Stderr,
			"\nnote: %d processes owned by other users were hidden — run `sudo portwatch` to see every port\n",
			stats.PIDsDenied)
	}
	return nil
}

func parseSort(name string) (ports.SortKey, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "port":
		return ports.SortPort, nil
	case "cpu":
		return ports.SortCPU, nil
	case "mem", "memory", "rss":
		return ports.SortMem, nil
	case "uptime", "age", "started":
		return ports.SortUptime, nil
	case "name", "process", "proc":
		return ports.SortName, nil
	case "pid":
		return ports.SortPID, nil
	default:
		return ports.SortPort, fmt.Errorf("unknown sort column %q (want port, cpu, mem, uptime, name or pid)", name)
	}
}

func sortKeyDesc(k ports.SortKey) bool {
	return k == ports.SortCPU || k == ports.SortMem
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// bindBool and friends register a long and short name for the same variable,
// which the standard flag package does not do on its own.
func bindBool(fs *flag.FlagSet, p *bool, long, short string, def bool, usage string) {
	fs.BoolVar(p, long, def, usage)
	fs.BoolVar(p, short, def, usage+" (shorthand)")
}

func bindString(fs *flag.FlagSet, p *string, long, short, def, usage string) {
	fs.StringVar(p, long, def, usage)
	fs.StringVar(p, short, def, usage+" (shorthand)")
}

func bindDuration(fs *flag.FlagSet, p *time.Duration, long, short string, def time.Duration, usage string) {
	fs.DurationVar(p, long, def, usage)
	fs.DurationVar(p, short, def, usage+" (shorthand)")
}
