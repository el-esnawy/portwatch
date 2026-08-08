//go:build darwin

// Package ports enumerates listening sockets on macOS and the processes that
// own them, straight from libproc — no shelling out to lsof.
package ports

/*
#cgo CFLAGS: -Wall -O2
#include "pwproc.h"
*/
import "C"

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/user"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"time"
	"unsafe"
)

const (
	maxSocketsPerPID = 512
	argsBufSize      = 64 * 1024
	maxPIDs          = 16384
)

// Row is one listening endpoint: a single (process, protocol, port) tuple.
// A process bound to the same port on both IPv4 and IPv6 collapses into one row.
type Row struct {
	Port     int           `json:"port"`
	Proto    string        `json:"proto"`
	Families string        `json:"families"`
	Addr     string        `json:"address"`
	PID      int           `json:"pid"`
	PPID     int           `json:"ppid"`
	Name     string        `json:"name"`
	User     string        `json:"user"`
	UID      uint32        `json:"uid"`
	Path     string        `json:"path"`
	Command  string        `json:"command"`
	CPU      float64       `json:"cpu_percent"`
	MemPct   float64       `json:"mem_percent"`
	RSS      uint64        `json:"rss_bytes"`
	Threads  int           `json:"threads"`
	Start    time.Time     `json:"started"`
	Uptime   time.Duration `json:"-"`
	UptimeS  float64       `json:"uptime_seconds"`
}

// Key uniquely identifies a row across refreshes so the UI can keep the
// cursor pinned to the same endpoint.
func (r Row) Key() string {
	return strconv.Itoa(r.PID) + "/" + r.Proto + "/" + strconv.Itoa(r.Port)
}

// Stats describes what a collection pass was able to see.
type Stats struct {
	PIDsScanned int
	PIDsDenied  int
	Elapsed     time.Duration
	Root        bool
}

// Partial reports whether processes were skipped for lack of privileges.
func (s Stats) Partial() bool { return s.PIDsDenied > 0 }

type cpuSample struct {
	ns uint64
	at time.Time
}

type argsCacheEntry struct {
	startSec uint64
	path     string
	command  string
}

// Collector holds the state needed to turn cumulative CPU counters into an
// instantaneous rate, plus caches for values that cannot change while a
// process lives.
type Collector struct {
	mu       sync.Mutex
	prevCPU  map[int]cpuSample
	argCache map[int]argsCacheEntry
	userName map[uint32]string
	totalMem uint64
	workers  int
}

// NewCollector returns a Collector ready for its first pass.
func NewCollector() *Collector {
	w := runtime.NumCPU()
	if w < 2 {
		w = 2
	}
	if w > 12 {
		w = 12
	}
	return &Collector{
		prevCPU:  make(map[int]cpuSample),
		argCache: make(map[int]argsCacheEntry),
		userName: make(map[uint32]string),
		totalMem: uint64(C.pw_total_memory()),
		workers:  w,
	}
}

// Collect walks every visible process and returns its listening endpoints.
// When includeUDP is false only TCP sockets in the LISTEN state are reported.
func (c *Collector) Collect(includeUDP bool) ([]Row, Stats, error) {
	started := time.Now()

	pids, err := listPIDs()
	if err != nil {
		return nil, Stats{}, err
	}

	type result struct {
		rows   []Row
		denied bool
	}

	jobs := make(chan int)
	out := make(chan result, c.workers)
	var wg sync.WaitGroup

	for i := 0; i < c.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			socks := make([]C.pw_sock, maxSocketsPerPID)
			argbuf := make([]byte, argsBufSize)
			for pid := range jobs {
				rows, denied := c.inspect(pid, includeUDP, socks, argbuf, started)
				if len(rows) > 0 || denied {
					out <- result{rows: rows, denied: denied}
				}
			}
		}()
	}

	go func() {
		for _, pid := range pids {
			jobs <- pid
		}
		close(jobs)
		wg.Wait()
		close(out)
	}()

	var rows []Row
	stats := Stats{PIDsScanned: len(pids), Root: os.Geteuid() == 0}
	for r := range out {
		if r.denied {
			stats.PIDsDenied++
		}
		rows = append(rows, r.rows...)
	}

	c.pruneCaches(pids)
	stats.Elapsed = time.Since(started)

	SortRows(rows, SortPort, false)
	return rows, stats, nil
}

// inspect gathers every listening socket for one pid. The scratch buffers are
// owned by the calling worker so the hot path allocates nothing per process.
func (c *Collector) inspect(pid int, includeUDP bool, socks []C.pw_sock, argbuf []byte, now time.Time) ([]Row, bool) {
	n := C.pw_pid_sockets(
		C.int32_t(pid),
		&socks[0],
		C.int(len(socks)),
		C.int(boolToInt(includeUDP)),
	)
	if n < 0 {
		// Almost always EPERM: another user owns this process.
		return nil, true
	}
	if n == 0 {
		return nil, false
	}

	var pi C.pw_proc
	if C.pw_proc_info(C.int32_t(pid), &pi) != 0 {
		return nil, false
	}

	// Merge sockets that differ only by address family or bind address.
	type group struct {
		proto    string
		port     int
		v4, v6   bool
		wildcard bool
		addrs    []string
		seen     map[string]bool
	}
	groups := make(map[string]*group)
	order := make([]string, 0, 8)

	for i := 0; i < int(n); i++ {
		s := socks[i]
		proto := "TCP"
		if int(s.proto) == C.PW_PROTO_UDP {
			proto = "UDP"
		}
		port := int(s.lport)
		key := proto + ":" + strconv.Itoa(port)

		g, ok := groups[key]
		if !ok {
			g = &group{proto: proto, port: port, seen: map[string]bool{}}
			groups[key] = g
			order = append(order, key)
		}
		if int(s.family) == 6 {
			g.v6 = true
		} else {
			g.v4 = true
		}

		addr := C.GoString(&s.laddr[0])
		if addr == "0.0.0.0" || addr == "::" {
			g.wildcard = true
		} else if !g.seen[addr] {
			g.seen[addr] = true
			g.addrs = append(g.addrs, addr)
		}
	}

	meta := c.metadata(pid, &pi, argbuf, now)
	rows := make([]Row, 0, len(order))
	for _, key := range order {
		g := groups[key]
		r := meta
		r.Proto = g.proto
		r.Port = g.port
		r.Families = familyLabel(g.v4, g.v6)
		r.Addr = addrLabel(g.wildcard, g.addrs)
		rows = append(rows, r)
	}
	return rows, false
}

// metadata builds the per-process half of a Row: identity, resources, and the
// CPU rate derived from the previous sample.
func (c *Collector) metadata(pid int, pi *C.pw_proc, argbuf []byte, now time.Time) Row {
	start := time.Unix(int64(pi.start_sec), 0)
	uptime := now.Sub(start)
	if uptime < 0 {
		uptime = 0
	}

	cpuNS := uint64(pi.cpu_ns)

	c.mu.Lock()
	prev, hadPrev := c.prevCPU[pid]
	c.prevCPU[pid] = cpuSample{ns: cpuNS, at: now}

	var cpuPct float64
	switch {
	case hadPrev && now.After(prev.at) && cpuNS >= prev.ns:
		// Instantaneous: CPU nanoseconds burned per nanosecond of wall clock.
		elapsed := float64(now.Sub(prev.at))
		if elapsed > 0 {
			cpuPct = float64(cpuNS-prev.ns) / elapsed * 100
		}
	case uptime > 0:
		// First sighting: fall back to the lifetime average, which is what ps
		// reports, rather than showing a misleading 0.0 on the opening frame.
		cpuPct = float64(cpuNS) / float64(uptime) * 100
	}

	uid := uint32(pi.uid)
	uname, ok := c.userName[uid]
	if !ok {
		uname = lookupUser(uid)
		c.userName[uid] = uname
	}

	cached, hit := c.argCache[pid]
	if !hit || cached.startSec != uint64(pi.start_sec) {
		path := procPath(pid)
		cached = argsCacheEntry{
			startSec: uint64(pi.start_sec),
			path:     path,
			command:  procCommand(pid, argbuf, path),
		}
		c.argCache[pid] = cached
	}
	c.mu.Unlock()

	var memPct float64
	if c.totalMem > 0 {
		memPct = float64(pi.rss) / float64(c.totalMem) * 100
	}

	return Row{
		PID:     pid,
		PPID:    int(pi.ppid),
		Name:    C.GoString(&pi.comm[0]),
		User:    uname,
		UID:     uid,
		Path:    cached.path,
		Command: cached.command,
		CPU:     cpuPct,
		MemPct:  memPct,
		RSS:     uint64(pi.rss),
		Threads: int(pi.threads),
		Start:   start,
		Uptime:  uptime,
		UptimeS: uptime.Seconds(),
	}
}

// pruneCaches drops entries for processes that have exited so a long-running
// session does not leak memory as pids churn.
func (c *Collector) pruneCaches(pids []int) {
	live := make(map[int]bool, len(pids))
	for _, p := range pids {
		live[p] = true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for pid := range c.prevCPU {
		if !live[pid] {
			delete(c.prevCPU, pid)
		}
	}
	for pid := range c.argCache {
		if !live[pid] {
			delete(c.argCache, pid)
		}
	}
}

func listPIDs() ([]int, error) {
	buf := make([]C.int32_t, maxPIDs)
	n := C.pw_list_pids(&buf[0], C.int(len(buf)))
	if n < 0 {
		return nil, fmt.Errorf("proc_listpids failed")
	}
	pids := make([]int, 0, int(n))
	for i := 0; i < int(n); i++ {
		if buf[i] > 0 {
			pids = append(pids, int(buf[i]))
		}
	}
	return pids, nil
}

// parentOf returns the parent pid, used to detect whether closing a process
// would take down portwatch's own terminal.
func parentOf(pid int) (int, bool) {
	var pi C.pw_proc
	if C.pw_proc_info(C.int32_t(pid), &pi) != 0 {
		return 0, false
	}
	return int(pi.ppid), true
}

func procPath(pid int) string {
	buf := make([]byte, 4096)
	n := C.pw_proc_path(C.int32_t(pid), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf)))
	if n <= 0 {
		return ""
	}
	return string(buf[:n])
}

// procCommand reconstructs the full argv from the KERN_PROCARGS2 blob, whose
// layout is: argc (int32), exec path, NUL padding, then argc NUL-terminated
// arguments.
func procCommand(pid int, buf []byte, fallback string) string {
	n := C.pw_proc_args(C.int32_t(pid), (*C.char)(unsafe.Pointer(&buf[0])), C.int(len(buf)))
	if n < 4 {
		return fallback
	}
	blob := buf[:int(n)]

	argc := int(binary.LittleEndian.Uint32(blob[:4]))
	if argc <= 0 {
		return fallback
	}
	rest := blob[4:]

	// Skip the exec path and the NUL padding that follows it.
	i := 0
	for i < len(rest) && rest[i] != 0 {
		i++
	}
	for i < len(rest) && rest[i] == 0 {
		i++
	}

	args := make([]string, 0, argc)
	for len(args) < argc && i < len(rest) {
		j := i
		for j < len(rest) && rest[j] != 0 {
			j++
		}
		args = append(args, string(rest[i:j]))
		i = j + 1
	}
	if len(args) == 0 {
		return fallback
	}
	return joinArgs(args)
}

func lookupUser(uid uint32) string {
	u, err := user.LookupId(strconv.FormatUint(uint64(uid), 10))
	if err != nil || u.Username == "" {
		return strconv.FormatUint(uint64(uid), 10)
	}
	return u.Username
}

func familyLabel(v4, v6 bool) string {
	switch {
	case v4 && v6:
		return "4/6"
	case v6:
		return "6"
	default:
		return "4"
	}
}

func addrLabel(wildcard bool, addrs []string) string {
	if wildcard {
		return "*"
	}
	if len(addrs) == 0 {
		return "*"
	}
	sort.Strings(addrs)
	if len(addrs) == 1 {
		return addrs[0]
	}
	return addrs[0] + " +" + strconv.Itoa(len(addrs)-1)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
