//go:build darwin

package ui

import (
	"sort"
	"strings"

	"github.com/el-esnawy/portwatch/internal/ports"
)

// colGap is the number of spaces between columns.
const colGap = 1

// column describes one table column and how it behaves when the terminal is
// too narrow to show everything.
type column struct {
	title  string
	min    int
	pref   int
	flex   bool // absorbs leftover width
	greedy bool // absorbs *all* remaining width after other flex columns
	right  bool // right-align the cell
	// priority orders which columns survive a narrow terminal: lower is kept
	// longer. Port and process name are the two things the tool exists to show,
	// so they are never dropped.
	priority int
	render   func(r ports.Row) string
}

// sized is a column paired with the width it was allotted for the current
// terminal size.
type sized struct {
	column
	width int
}

func allColumns() []column {
	return []column{
		{title: "PORT", min: 5, pref: 6, right: true, priority: 0,
			render: func(r ports.Row) string { return itoa(r.Port) }},
		{title: "PROTO", min: 5, pref: 5, priority: 3,
			render: func(r ports.Row) string { return r.Proto }},
		{title: "IP", min: 3, pref: 3, priority: 6,
			render: func(r ports.Row) string { return r.Families }},
		{title: "PID", min: 6, pref: 7, right: true, priority: 1,
			render: func(r ports.Row) string { return itoa(r.PID) }},
		{title: "PROCESS", min: 10, pref: 22, flex: true, priority: 0,
			render: func(r ports.Row) string { return r.Name }},
		{title: "USER", min: 6, pref: 9, priority: 5,
			render: func(r ports.Row) string { return r.User }},
		{title: "CPU%", min: 5, pref: 6, right: true, priority: 2,
			render: func(r ports.Row) string { return ports.FormatCPU(r.CPU) }},
		{title: "MEM", min: 6, pref: 7, right: true, priority: 2,
			render: func(r ports.Row) string { return ports.FormatBytes(r.RSS) }},
		{title: "UPTIME", min: 7, pref: 8, right: true, priority: 4,
			render: func(r ports.Row) string { return ports.FormatDuration(r.Uptime) }},
		{title: "ADDRESS", min: 7, pref: 15, flex: true, priority: 7,
			render: func(r ports.Row) string { return r.Addr }},
		{title: "COMMAND", min: 12, pref: 40, flex: true, greedy: true, priority: 8,
			render: func(r ports.Row) string { return r.Command }},
	}
}

// layout picks which columns fit in width and how wide each one gets.
// Columns are dropped by descending priority until the minimum widths fit,
// then leftover space is handed to the flexible columns.
func layout(width int) []sized {
	cols := allColumns()
	keep := make([]bool, len(cols))
	for i := range keep {
		keep[i] = true
	}

	fits := func() (int, bool) {
		total, n := 0, 0
		for i, c := range cols {
			if !keep[i] {
				continue
			}
			total += c.min
			n++
		}
		if n > 0 {
			total += (n - 1) * colGap
		}
		return total, total <= width
	}

	// Drop the least essential column until the rest fit.
	for {
		_, ok := fits()
		if ok {
			break
		}
		worst, worstPri := -1, -1
		for i, c := range cols {
			if !keep[i] {
				continue
			}
			if c.priority > worstPri {
				worst, worstPri = i, c.priority
			}
		}
		// Priority-0 columns are load-bearing; stop dropping and let the table
		// overflow rather than render something meaningless.
		if worst < 0 || worstPri == 0 {
			break
		}
		keep[worst] = false
	}

	out := make([]sized, 0, len(cols))
	for i, c := range cols {
		if keep[i] {
			out = append(out, sized{column: c, width: c.min})
		}
	}
	if len(out) == 0 {
		return out
	}

	used := 0
	for _, s := range out {
		used += s.width
	}
	used += (len(out) - 1) * colGap
	spare := width - used
	if spare <= 0 {
		return out
	}

	// Bring every column up to its preferred width, most important first, so a
	// mid-width terminal spends its slack on the columns that matter rather
	// than leaving "postgres" clipped to "postg…" beside a roomy command.
	order := make([]int, len(out))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool {
		return out[order[a]].priority < out[order[b]].priority
	})

	for _, i := range order {
		if spare == 0 {
			break
		}
		want := out[i].pref - out[i].width
		if want <= 0 {
			continue
		}
		if want > spare {
			want = spare
		}
		out[i].width += want
		spare -= want
	}

	// Anything still left goes to the greedy column so the command line uses
	// the full terminal instead of leaving a ragged gap.
	if spare > 0 {
		target := -1
		for i := range out {
			if out[i].greedy {
				target = i
			}
		}
		if target == -1 {
			for i := range out {
				if out[i].flex {
					target = i
				}
			}
		}
		if target >= 0 {
			out[target].width += spare
		}
	}

	return out
}

// cell pads or truncates a value to exactly w characters.
func cell(s string, w int, right bool) string {
	if w <= 0 {
		return ""
	}
	s = ports.Truncate(s, w)
	pad := w - runeLen(s)
	if pad <= 0 {
		return s
	}
	if right {
		return strings.Repeat(" ", pad) + s
	}
	return s + strings.Repeat(" ", pad)
}

func runeLen(s string) int { return len([]rune(s)) }
