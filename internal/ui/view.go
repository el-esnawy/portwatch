//go:build darwin

package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/el-esnawy/portwatch/internal/ports"
)

const detailLines = 4

// View renders the whole frame. Every branch emits exactly the number of lines
// chromeLines() accounts for, so the table never jitters between refreshes.
func (m Model) View() string {
	if !m.ready {
		return mutedStyle.Render("starting portwatch…")
	}
	if m.mode == modeHelp {
		return m.renderHelp()
	}
	if m.err != nil {
		return dangerStyle.Render("portwatch: "+m.err.Error()) + "\n" +
			mutedStyle.Render("press q to quit")
	}

	cols := layout(m.width)

	var b strings.Builder
	b.WriteString(m.renderTitle())
	b.WriteByte('\n')

	if m.showWarnLine() {
		b.WriteString(m.renderWarnLine())
		b.WriteByte('\n')
	}

	b.WriteString(m.renderColumnHeader(cols))
	b.WriteByte('\n')

	b.WriteString(m.renderRows(cols))

	if m.detailVisible() {
		b.WriteString(mutedStyle.Render(strings.Repeat("─", maxInt(m.width, 1))))
		b.WriteByte('\n')
		b.WriteString(m.renderDetail())
	}

	b.WriteString(m.renderFooter())
	return b.String()
}

func (m Model) renderTitle() string {
	proto := "TCP"
	if m.includeUDP {
		proto = "TCP+UDP"
	}

	left := titleStyle.Render("portwatch") + " " + mutedStyle.Render(fmt.Sprintf(
		"%s · %s · sort %s %s",
		pluralPorts(len(m.view)), proto, m.sortKey.Label(), arrow(m.sortDesc),
	))
	if m.filter != "" {
		left += " " + accentStyle.Render("/"+m.filter)
	}

	right := mutedStyle.Render(fmt.Sprintf(
		"%d procs in %s", m.stats.PIDsScanned, m.stats.Elapsed.Round(100*time.Microsecond),
	))

	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ports.Truncate(left, m.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) renderWarnLine() string {
	msg := fmt.Sprintf(
		"⚠ %d processes owned by other users are hidden — run `sudo portwatch` to see every port",
		m.stats.PIDsDenied,
	)
	return warnStyle.Render(ports.Truncate(msg, m.width))
}

func (m Model) renderColumnHeader(cols []sized) string {
	parts := make([]string, 0, len(cols))
	for _, c := range cols {
		parts = append(parts, cell(c.title, c.width, c.right))
	}
	line := strings.Join(parts, strings.Repeat(" ", colGap))
	return headerStyle.Render(padRight(line, m.width))
}

func (m Model) renderRows(cols []sized) string {
	rows := m.visibleRows()
	var b strings.Builder

	if len(m.view) == 0 {
		b.WriteString(m.renderEmptyState())
		b.WriteByte('\n')
		for i := 1; i < rows; i++ {
			b.WriteByte('\n')
		}
		return b.String()
	}

	for i := 0; i < rows; i++ {
		idx := m.top + i
		if idx >= len(m.view) {
			b.WriteByte('\n')
			continue
		}
		b.WriteString(m.renderRow(cols, m.view[idx], idx == m.cursor))
		b.WriteByte('\n')
	}
	return b.String()
}

func (m Model) renderRow(cols []sized, r ports.Row, selected bool) string {
	parts := make([]string, 0, len(cols))
	for _, c := range cols {
		text := cell(c.render(r), c.width, c.right)
		if selected {
			// The highlight is applied to the finished line, so cells stay
			// unstyled here and the band renders as one solid block.
			parts = append(parts, text)
			continue
		}
		parts = append(parts, styleCell(c.title, text, r))
	}

	line := strings.Join(parts, strings.Repeat(" ", colGap))
	if selected {
		return selectedStyle.Render(padRight(line, m.width))
	}
	return line
}

// styleCell colors a cell according to what it means: ports are the subject of
// the tool, hot CPU and root ownership are the things worth catching the eye.
func styleCell(title, text string, r ports.Row) string {
	switch title {
	case "PORT":
		return portStyle.Render(text)
	case "PROCESS":
		return nameStyle.Render(text)
	case "CPU%":
		switch {
		case r.CPU >= 50:
			return dangerStyle.Render(text)
		case r.CPU >= 10:
			return warnStyle.Render(text)
		}
		return text
	case "USER":
		if r.User == "root" {
			return warnStyle.Render(text)
		}
		return text
	case "PROTO", "IP", "ADDRESS", "COMMAND":
		return mutedStyle.Render(text)
	}
	return text
}

func (m Model) renderEmptyState() string {
	if m.filter != "" {
		return mutedStyle.Render(ports.Truncate(
			fmt.Sprintf("No ports match %q — press esc to clear the filter.", m.filter), m.width))
	}
	msg := "No listening TCP ports found."
	if m.includeUDP {
		msg = "No listening TCP ports or UDP binds found."
	}
	if m.stats.PIDsDenied > 0 && !m.stats.Root {
		msg += " Other users' processes are hidden — try `sudo portwatch`."
	}
	return mutedStyle.Render(ports.Truncate(msg, m.width))
}

func (m Model) renderDetail() string {
	r := m.view[m.cursor]

	label := func(s string) string { return mutedStyle.Render(cell(s, 8, false)) }

	service := ports.ServiceName(r.Port)
	if service != "" {
		service = " (" + service + ")"
	}

	l1 := label("PROCESS") + nameStyle.Render(r.Name) + mutedStyle.Render(fmt.Sprintf(
		"  pid %d · ppid %d · %s · %d threads · started %s",
		r.PID, r.PPID, r.User, r.Threads, ports.FormatStart(r.Start),
	))

	l2 := label("LISTEN") + portStyle.Render(fmt.Sprintf("%s %s port %d", r.Proto, r.Families, r.Port)) +
		mutedStyle.Render(fmt.Sprintf(
			"%s · bound %s · cpu %s%% · rss %s (%.1f%% of RAM) · up %s",
			service, r.Addr, ports.FormatCPU(r.CPU), ports.FormatBytes(r.RSS), r.MemPct,
			ports.FormatDuration(r.Uptime),
		))

	l3 := label("COMMAND") + valueOrDash(r.Command)
	l4 := label("PATH") + mutedStyle.Render(valueOrDash(r.Path))

	lines := []string{l1, l2, l3, l4}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(truncateStyled(l, m.width))
		b.WriteByte('\n')
	}
	return b.String()
}

func (m Model) renderFooter() string {
	switch {
	case m.mode == modeConfirm:
		return m.renderConfirm()

	case m.mode == modeFilter:
		return accentStyle.Render("filter: ") + m.filter + accentStyle.Render("▌") +
			mutedStyle.Render("   enter apply · esc cancel")

	case m.status != "" && time.Since(m.statusAt) < statusTTL:
		style := mutedStyle
		switch m.statusKind {
		case statusGood:
			style = goodStyle
		case statusWarn:
			style = warnStyle
		case statusError:
			style = dangerStyle
		}
		return style.Render(ports.Truncate(m.status, m.width))

	default:
		return m.renderKeyHints()
	}
}

func (m Model) renderConfirm() string {
	r := m.pending
	prefix := confirmStyle.Render("Close")
	if m.pendingAncestor {
		prefix = dangerBar.Render("⚠ THIS IS YOUR OWN TERMINAL — close")
	}

	msg := fmt.Sprintf(" %s (pid %d) holding %s port %d?  ", r.Name, r.PID, r.Proto, r.Port)
	keys := keyStyle.Render("[y]") + mutedStyle.Render(" terminate   ") +
		keyStyle.Render("[n]") + mutedStyle.Render(" cancel")

	return truncateStyled(prefix+confirmStyle.Render(msg)+keys, m.width)
}

func (m Model) renderKeyHints() string {
	type hint struct{ key, desc string }
	hints := []hint{
		{"↑↓", "move"}, {"c", "close"}, {"d", "detail"}, {"s", "sort"},
		{"/", "filter"}, {"u", "udp"}, {"r", "refresh"}, {"?", "help"}, {"q", "quit"},
	}

	var parts []string
	for _, h := range hints {
		parts = append(parts, keyStyle.Render(h.key)+" "+mutedStyle.Render(h.desc))
	}
	return truncateStyled(strings.Join(parts, mutedStyle.Render(" · ")), m.width)
}

func (m Model) renderHelp() string {
	type row struct{ key, desc string }
	sections := []struct {
		name string
		rows []row
	}{
		{"navigate", []row{
			{"↑ / k", "move up"},
			{"↓ / j", "move down"},
			{"pgup / pgdn", "page up and down"},
			{"g / G", "jump to first or last row"},
			{"d / enter", "toggle the detail panel"},
		}},
		{"act", []row{
			{"c", "close the selected process (SIGTERM, then SIGKILL after the grace period)"},
			{"r", "refresh now"},
		}},
		{"shape the table", []row{
			{"s", "cycle sort: port, cpu, mem, uptime, name, pid"},
			{"S", "reverse the sort direction"},
			{"/", "filter by port, process, user, address or command"},
			{"esc", "clear the filter"},
			{"u", "include UDP binds as well as TCP listeners"},
		}},
		{"leave", []row{
			{"q / ctrl+c", "quit"},
		}},
	}

	var b strings.Builder
	b.WriteString(titleStyle.Render("portwatch — keys"))
	b.WriteString("\n\n")
	for _, s := range sections {
		b.WriteString(headerStyle.Render(strings.ToUpper(s.name)))
		b.WriteByte('\n')
		for _, r := range s.rows {
			b.WriteString("  " + keyStyle.Render(cell(r.key, 12, false)) + mutedStyle.Render(r.desc) + "\n")
		}
		b.WriteByte('\n')
	}
	b.WriteString(mutedStyle.Render("Processes owned by other users are only visible when portwatch runs under sudo."))
	b.WriteString("\n\n")
	b.WriteString(mutedStyle.Render("press any key to go back"))
	return b.String()
}

func valueOrDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

// truncateStyled trims a line that already contains ANSI sequences, measuring
// by visible width rather than byte length.
func truncateStyled(s string, width int) string {
	if width <= 0 || lipgloss.Width(s) <= width {
		return s
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(s)
}

func pluralPorts(n int) string {
	if n == 1 {
		return "1 port"
	}
	return fmt.Sprintf("%d ports", n)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
