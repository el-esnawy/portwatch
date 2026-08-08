//go:build darwin

package ports

import (
	"sort"
	"strconv"
	"strings"
	"time"
)

func itoa(v int) string     { return strconv.Itoa(v) }
func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func formatFloat(v float64, decimals int) string {
	return strconv.FormatFloat(v, 'f', decimals, 64)
}

// SortKey identifies a column the table can be ordered by.
type SortKey int

const (
	SortPort SortKey = iota
	SortCPU
	SortMem
	SortUptime
	SortName
	SortPID
)

// Label is the human name of the sort key, shown in the status bar.
func (s SortKey) Label() string {
	switch s {
	case SortCPU:
		return "cpu"
	case SortMem:
		return "mem"
	case SortUptime:
		return "uptime"
	case SortName:
		return "name"
	case SortPID:
		return "pid"
	default:
		return "port"
	}
}

// Next cycles to the following sort key, wrapping at the end.
func (s SortKey) Next() SortKey {
	if s >= SortPID {
		return SortPort
	}
	return s + 1
}

// SortRows orders rows in place. Ties fall back to port then pid so the
// ordering stays stable between refreshes and the cursor does not jitter.
func SortRows(rows []Row, key SortKey, desc bool) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		var less bool
		switch key {
		case SortCPU:
			if a.CPU != b.CPU {
				less = a.CPU < b.CPU
			} else {
				less = a.Port < b.Port
			}
		case SortMem:
			if a.RSS != b.RSS {
				less = a.RSS < b.RSS
			} else {
				less = a.Port < b.Port
			}
		case SortUptime:
			if !a.Start.Equal(b.Start) {
				less = a.Start.After(b.Start) // youngest first when ascending
			} else {
				less = a.Port < b.Port
			}
		case SortName:
			an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
			if an != bn {
				less = an < bn
			} else {
				less = a.Port < b.Port
			}
		case SortPID:
			if a.PID != b.PID {
				less = a.PID < b.PID
			} else {
				less = a.Port < b.Port
			}
		default:
			if a.Port != b.Port {
				less = a.Port < b.Port
			} else {
				less = a.PID < b.PID
			}
		}
		if desc {
			return !less
		}
		return less
	})
}

// Filter keeps rows matching a case-insensitive substring across the fields a
// user would plausibly search: port, process, user, address and command.
func Filter(rows []Row, q string) []Row {
	q = strings.TrimSpace(strings.ToLower(q))
	if q == "" {
		return rows
	}
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		hay := strings.ToLower(strings.Join([]string{
			itoa(r.Port), r.Proto, r.Name, r.User, r.Addr, r.Command, itoa(r.PID),
		}, " "))
		if strings.Contains(hay, q) {
			out = append(out, r)
		}
	}
	return out
}

// FormatBytes renders a byte count in the compact form top(1) uses.
func FormatBytes(b uint64) string {
	const unit = 1024
	if b < unit {
		return itoa(int(b)) + "B"
	}
	units := []string{"K", "M", "G", "T", "P"}
	val := float64(b)
	i := -1
	for val >= unit && i < len(units)-1 {
		val /= unit
		i++
	}
	switch {
	case val >= 100:
		return trimZero(val, 0) + units[i]
	case val >= 10:
		return trimZero(val, 1) + units[i]
	default:
		return trimZero(val, 1) + units[i]
	}
}

// FormatDuration renders an uptime at two levels of precision, which is enough
// to tell "just started" from "up for weeks" at a glance.
func FormatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int64(d.Seconds())
	switch {
	case s < 60:
		return itoa64(s) + "s"
	case s < 3600:
		return itoa64(s/60) + "m" + pad2(s%60) + "s"
	case s < 86400:
		return itoa64(s/3600) + "h" + pad2((s%3600)/60) + "m"
	default:
		days := s / 86400
		return itoa64(days) + "d" + pad2((s%86400)/3600) + "h"
	}
}

// FormatCPU keeps the column narrow while staying readable at both ends of the
// range: sub-1% values keep a decimal, large values do not need one.
func FormatCPU(p float64) string {
	switch {
	case p <= 0:
		return "0"
	case p < 0.1:
		return "<0.1"
	case p < 10:
		return trimZero(p, 1)
	default:
		return trimZero(p, 0)
	}
}

// FormatStart renders the wall-clock time a process began.
func FormatStart(t time.Time) string {
	if t.IsZero() || t.Unix() <= 0 {
		return "-"
	}
	if time.Since(t) < 24*time.Hour {
		return t.Format("15:04:05")
	}
	return t.Format("Jan 02 15:04")
}

// ServiceName returns the conventional name for a well-known port. It uses a
// curated list rather than /etc/services, whose entries for common dev ports
// (3000, 5000, 8080) name obsolete protocols nobody is actually running.
func ServiceName(port int) string {
	if name, ok := wellKnown[port]; ok {
		return name
	}
	return ""
}

var wellKnown = map[int]string{
	22:    "ssh",
	25:    "smtp",
	53:    "dns",
	80:    "http",
	443:   "https",
	587:   "smtp-submission",
	631:   "ipp/cups",
	1433:  "mssql",
	1521:  "oracle",
	3000:  "dev server (node/rails)",
	3001:  "dev server",
	3306:  "mysql/mariadb",
	4000:  "dev server",
	4200:  "angular dev server",
	5000:  "flask / airplay",
	5173:  "vite dev server",
	5432:  "postgresql",
	5672:  "amqp/rabbitmq",
	6379:  "redis",
	7000:  "airplay",
	8000:  "http dev (django/uvicorn)",
	8080:  "http alternate",
	8081:  "http alternate",
	8443:  "https alternate",
	8888:  "jupyter / http alt",
	9000:  "php-fpm / sonarqube",
	9092:  "kafka",
	9200:  "elasticsearch",
	9229:  "node inspector",
	11211: "memcached",
	27017: "mongodb",
	50051: "grpc",
}

// joinArgs rebuilds a shell-ish command line, quoting only the arguments that
// would otherwise be ambiguous.
func joinArgs(args []string) string {
	var b strings.Builder
	for i, a := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if a == "" {
			b.WriteString(`""`)
			continue
		}
		if strings.ContainsAny(a, " \t\"'") {
			b.WriteByte('"')
			b.WriteString(strings.ReplaceAll(a, `"`, `\"`))
			b.WriteByte('"')
			continue
		}
		b.WriteString(a)
	}
	return b.String()
}

// Truncate shortens s to width, marking the cut with an ellipsis.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= width {
		return s
	}
	if width == 1 {
		return "…"
	}
	return string(r[:width-1]) + "…"
}

func trimZero(v float64, decimals int) string {
	s := formatFloat(v, decimals)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		s = strings.TrimSuffix(s, ".")
	}
	return s
}

func pad2(v int64) string {
	if v < 10 {
		return "0" + itoa64(v)
	}
	return itoa64(v)
}
