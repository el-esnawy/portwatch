//go:build darwin

// Package ui implements portwatch's interactive terminal table.
package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/el-esnawy/portwatch/internal/ports"
)

type mode int

const (
	modeNormal mode = iota
	modeFilter
	modeConfirm
	modeHelp
)

type statusKind int

const (
	statusInfo statusKind = iota
	statusGood
	statusWarn
	statusError
)

const statusTTL = 6 * time.Second

// Options configures a portwatch session.
type Options struct {
	Interval   time.Duration
	Grace      time.Duration
	IncludeUDP bool
	Filter     string
}

// Model is the Bubble Tea model backing the table.
type Model struct {
	coll    *ports.Collector
	opts    Options
	initial bool

	all   []ports.Row
	view  []ports.Row
	stats ports.Stats
	err   error

	cursor int
	top    int
	selKey string

	width, height int
	ready         bool

	sortKey    ports.SortKey
	sortDesc   bool
	includeUDP bool
	showDetail bool

	mode      mode
	filter    string
	prevFiter string

	pending         ports.Row
	pendingAncestor bool
	closing         bool

	status     string
	statusKind statusKind
	statusAt   time.Time
}

// New builds a Model ready to be handed to tea.NewProgram.
func New(opts Options) Model {
	if opts.Interval <= 0 {
		opts.Interval = 2 * time.Second
	}
	if opts.Grace <= 0 {
		opts.Grace = ports.DefaultGrace
	}
	return Model{
		coll:       ports.NewCollector(),
		opts:       opts,
		initial:    true,
		sortKey:    ports.SortPort,
		includeUDP: opts.IncludeUDP,
		filter:     opts.Filter,
	}
}

type refreshMsg struct {
	rows  []ports.Row
	stats ports.Stats
	err   error
}

type tickMsg time.Time

type closeResultMsg struct {
	row     ports.Row
	outcome ports.CloseOutcome
	err     error
}

// Init kicks off the first collection and the refresh timer.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.refreshCmd(), tickCmd(m.opts.Interval))
}

func (m Model) refreshCmd() tea.Cmd {
	coll, udp := m.coll, m.includeUDP
	return func() tea.Msg {
		rows, stats, err := coll.Collect(udp)
		return refreshMsg{rows: rows, stats: stats, err: err}
	}
}

func tickCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func closeCmd(row ports.Row, grace time.Duration) tea.Cmd {
	return func() tea.Msg {
		outcome, err := ports.Close(row.PID, grace)
		return closeResultMsg{row: row, outcome: outcome, err: err}
	}
}

// Update handles input, refreshes, and the result of a close request.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.ready = true
		return m, nil

	case tickMsg:
		return m, tea.Batch(m.refreshCmd(), tickCmd(m.opts.Interval))

	case refreshMsg:
		m.initial = false
		m.err = msg.err
		if msg.err == nil {
			m.all = msg.rows
			m.stats = msg.stats
			m.rebuild()
		}
		return m, nil

	case closeResultMsg:
		m.closing = false
		m.applyCloseResult(msg)
		return m, m.refreshCmd()

	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.mode {
	case modeFilter:
		return m.handleFilterKey(msg)
	case modeConfirm:
		return m.handleConfirmKey(msg)
	case modeHelp:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		m.mode = modeNormal
		return m, nil
	}

	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit

	case "up", "k":
		m.moveCursor(-1)
	case "down", "j":
		m.moveCursor(1)
	case "pgup", "ctrl+b":
		m.moveCursor(-m.visibleRows())
	case "pgdown", "ctrl+f":
		m.moveCursor(m.visibleRows())
	case "home", "g":
		m.setCursor(0)
	case "end", "G":
		m.setCursor(len(m.view) - 1)

	case "c":
		return m.beginClose()

	case "s":
		m.sortKey = m.sortKey.Next()
		m.sortDesc = defaultDesc(m.sortKey)
		m.rebuild()
		m.setStatus("sorted by "+m.sortKey.Label()+" "+arrow(m.sortDesc), statusInfo)
	case "S":
		m.sortDesc = !m.sortDesc
		m.rebuild()
		m.setStatus("sorted by "+m.sortKey.Label()+" "+arrow(m.sortDesc), statusInfo)

	case "/":
		m.mode = modeFilter
		m.prevFiter = m.filter
	case "esc":
		if m.filter != "" {
			m.filter = ""
			m.rebuild()
			m.setStatus("filter cleared", statusInfo)
		}

	case "u":
		m.includeUDP = !m.includeUDP
		if m.includeUDP {
			m.setStatus("showing TCP listeners and UDP binds", statusInfo)
		} else {
			m.setStatus("showing TCP listeners only", statusInfo)
		}
		return m, m.refreshCmd()

	case "r":
		m.setStatus("refreshed", statusInfo)
		return m, m.refreshCmd()

	case "d", "enter":
		m.showDetail = !m.showDetail

	case "?":
		m.mode = modeHelp
	}

	return m, nil
}

func (m Model) handleFilterKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlC:
		return m, tea.Quit
	case tea.KeyEsc:
		m.filter = m.prevFiter
		m.mode = modeNormal
		m.rebuild()
	case tea.KeyEnter:
		m.mode = modeNormal
	case tea.KeyBackspace:
		if r := []rune(m.filter); len(r) > 0 {
			m.filter = string(r[:len(r)-1])
			m.rebuild()
		}
	case tea.KeyCtrlU:
		m.filter = ""
		m.rebuild()
	case tea.KeyRunes, tea.KeySpace:
		m.filter += string(msg.Runes)
		if msg.Type == tea.KeySpace {
			m.filter += " "
		}
		m.rebuild()
	}
	return m, nil
}

func (m Model) handleConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "y", "Y":
		m.mode = modeNormal
		m.closing = true
		row := m.pending
		m.setStatus(fmt.Sprintf("closing %s (pid %d)…", row.Name, row.PID), statusWarn)
		return m, closeCmd(row, m.opts.Grace)
	default:
		m.mode = modeNormal
		m.setStatus("cancelled", statusInfo)
		return m, nil
	}
}

// beginClose validates the selection and arms the confirmation prompt.
// Nothing is signalled until the user answers y.
func (m Model) beginClose() (tea.Model, tea.Cmd) {
	if m.closing {
		m.setStatus("already closing a process", statusWarn)
		return m, nil
	}
	if len(m.view) == 0 {
		return m, nil
	}
	row := m.view[m.cursor]
	if row.PID <= 1 {
		m.setStatus("refusing to signal pid 1 (launchd)", statusError)
		return m, nil
	}
	m.pending = row
	m.pendingAncestor = ports.IsAncestor(row.PID)
	m.mode = modeConfirm
	return m, nil
}

func (m *Model) applyCloseResult(msg closeResultMsg) {
	row := msg.row
	switch {
	case msg.err != nil:
		if errors.Is(msg.err, ports.ErrProtected) {
			m.setStatus(msg.err.Error(), statusError)
		} else {
			m.setStatus(fmt.Sprintf("could not close %s (pid %d): %v", row.Name, row.PID, msg.err), statusError)
		}
	case msg.outcome == ports.ClosedForcefully:
		m.setStatus(fmt.Sprintf("port %d freed — %s (pid %d) ignored SIGTERM, sent SIGKILL", row.Port, row.Name, row.PID), statusGood)
	default:
		m.setStatus(fmt.Sprintf("port %d freed — %s (pid %d) exited", row.Port, row.Name, row.PID), statusGood)
	}
}

// rebuild reapplies the filter and sort, then restores the cursor to whatever
// endpoint it was on before, so a refresh never moves the selection underneath
// the user.
func (m *Model) rebuild() {
	rows := ports.Filter(m.all, m.filter)
	ports.SortRows(rows, m.sortKey, m.sortDesc)
	m.view = rows

	if m.selKey != "" {
		for i, r := range rows {
			if r.Key() == m.selKey {
				m.cursor = i
				m.clampScroll()
				return
			}
		}
	}
	m.clampCursor()
}

func (m *Model) moveCursor(delta int) { m.setCursor(m.cursor + delta) }

func (m *Model) setCursor(i int) {
	m.cursor = i
	m.clampCursor()
}

func (m *Model) clampCursor() {
	if len(m.view) == 0 {
		m.cursor, m.top, m.selKey = 0, 0, ""
		return
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor > len(m.view)-1 {
		m.cursor = len(m.view) - 1
	}
	m.selKey = m.view[m.cursor].Key()
	m.clampScroll()
}

func (m *Model) clampScroll() {
	rows := m.visibleRows()
	if rows <= 0 {
		m.top = 0
		return
	}
	if m.cursor < m.top {
		m.top = m.cursor
	}
	if m.cursor >= m.top+rows {
		m.top = m.cursor - rows + 1
	}
	if max := len(m.view) - rows; m.top > max {
		m.top = max
	}
	if m.top < 0 {
		m.top = 0
	}
}

func (m *Model) setStatus(s string, kind statusKind) {
	m.status, m.statusKind, m.statusAt = s, kind, time.Now()
}

// chromeLines counts every line the table does not get to use.
func (m Model) chromeLines() int {
	n := 1 // title
	if m.showWarnLine() {
		n++
	}
	n++ // column header
	if m.detailVisible() {
		n += detailLines + 1 // panel plus its rule
	}
	n++ // footer
	return n
}

// detailVisible suppresses the detail panel on short terminals, where it would
// crowd out the table it is describing.
func (m Model) detailVisible() bool {
	return m.showDetail && len(m.view) > 0 && m.height >= detailLines+8
}

func (m Model) visibleRows() int {
	n := m.height - m.chromeLines()
	if n < 1 {
		return 1
	}
	return n
}

func (m Model) showWarnLine() bool {
	return m.stats.PIDsDenied > 0 && !m.stats.Root
}

func defaultDesc(k ports.SortKey) bool {
	// Resource columns are most useful biggest-first.
	return k == ports.SortCPU || k == ports.SortMem
}

func arrow(desc bool) string {
	if desc {
		return "↓"
	}
	return "↑"
}

func itoa(v int) string { return strconv.Itoa(v) }

func padRight(s string, w int) string {
	if n := w - lipgloss.Width(s); n > 0 {
		return s + strings.Repeat(" ", n)
	}
	return s
}
