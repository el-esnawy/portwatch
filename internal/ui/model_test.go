//go:build darwin

package ui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/el-esnawy/portwatch/internal/ports"
)

func testRows() []ports.Row {
	now := time.Now()
	return []ports.Row{
		{Port: 3000, Proto: "TCP", Families: "6", Addr: "*", PID: 46641, PPID: 46640,
			Name: "node", User: "esnawy", CPU: 12.5, RSS: 19103744, MemPct: 0.1, Threads: 13,
			Start: now.Add(-42 * time.Minute), Uptime: 42 * time.Minute,
			Path: "/usr/local/bin/node", Command: "/usr/local/bin/node server.js --port 3000"},
		{Port: 5432, Proto: "TCP", Families: "4", Addr: "127.0.0.1", PID: 900,
			Name: "postgres", User: "postgres", CPU: 0.4, RSS: 52428800, MemPct: 0.3, Threads: 4,
			Start: now.Add(-72 * time.Hour), Uptime: 72 * time.Hour,
			Path: "/opt/homebrew/bin/postgres", Command: "/opt/homebrew/bin/postgres -D /opt/homebrew/var/postgres"},
		{Port: 7000, Proto: "TCP", Families: "4/6", Addr: "*", PID: 658,
			Name: "ControlCenter", User: "root", CPU: 63.2, RSS: 17825792, MemPct: 0.1, Threads: 9,
			Start: now.Add(-240 * time.Hour), Uptime: 240 * time.Hour,
			Path: "/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter",
			Command: "/System/Library/CoreServices/ControlCenter.app/Contents/MacOS/ControlCenter"},
	}
}

func newTestModel(t *testing.T, w, h int, rows []ports.Row, stats ports.Stats) Model {
	t.Helper()
	var tm tea.Model = New(Options{})
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: w, Height: h})
	tm, _ = tm.Update(refreshMsg{rows: rows, stats: stats})
	return tm.(Model)
}

func send(t *testing.T, m Model, msgs ...tea.Msg) Model {
	t.Helper()
	var tm tea.Model = m
	for _, msg := range msgs {
		tm, _ = tm.Update(msg)
	}
	return tm.(Model)
}

func key(s string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

// The frame must occupy the terminal exactly. One line too many and the alt
// screen scrolls, which makes the table jitter on every refresh.
func TestViewFillsTerminalHeightExactly(t *testing.T) {
	cases := []struct {
		name          string
		w, h          int
		rows          []ports.Row
		stats         ports.Stats
		detail        bool
		expectWarnBar bool
	}{
		{name: "standard", w: 120, h: 30, rows: testRows()},
		{name: "with detail", w: 120, h: 30, rows: testRows(), detail: true},
		{name: "narrow", w: 48, h: 20, rows: testRows()},
		{name: "short", w: 100, h: 8, rows: testRows(), detail: true},
		{name: "empty", w: 100, h: 24, rows: nil},
		{name: "denied warning", w: 100, h: 24, rows: testRows(),
			stats: ports.Stats{PIDsScanned: 500, PIDsDenied: 171}, expectWarnBar: true},
		{name: "more rows than viewport", w: 100, h: 9, rows: manyRows(50)},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := newTestModel(t, c.w, c.h, c.rows, c.stats)
			if c.detail {
				m = send(t, m, key("d"))
			}
			out := m.View()
			if got := len(strings.Split(out, "\n")); got != c.h {
				t.Errorf("rendered %d lines, terminal is %d tall", got, c.h)
			}
			if c.expectWarnBar && !strings.Contains(out, "sudo portwatch") {
				t.Error("expected the hidden-processes warning when pids were denied")
			}
		})
	}
}

func TestNoLineOverflowsTerminalWidth(t *testing.T) {
	m := newTestModel(t, 90, 24, testRows(), ports.Stats{PIDsScanned: 500, PIDsDenied: 3})
	m = send(t, m, key("d"))
	for i, line := range strings.Split(m.View(), "\n") {
		if w := len([]rune(line)); w > 90 {
			t.Errorf("line %d is %d wide, terminal is 90: %q", i, w, line)
		}
	}
}

func TestNavigationClampsAtBothEnds(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})

	m = send(t, m, tea.KeyMsg{Type: tea.KeyUp})
	if m.cursor != 0 {
		t.Errorf("cursor went above the first row: %d", m.cursor)
	}

	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown})
	if m.cursor != len(m.view)-1 {
		t.Errorf("cursor = %d, want last row %d", m.cursor, len(m.view)-1)
	}

	m = send(t, m, key("g"))
	if m.cursor != 0 {
		t.Errorf("g should jump to the top, cursor = %d", m.cursor)
	}
	m = send(t, m, key("G"))
	if m.cursor != len(m.view)-1 {
		t.Errorf("G should jump to the bottom, cursor = %d", m.cursor)
	}
}

func TestScrollKeepsCursorInsideViewport(t *testing.T) {
	m := newTestModel(t, 100, 12, manyRows(60), ports.Stats{})
	m = send(t, m, key("G"))
	if m.cursor < m.top || m.cursor >= m.top+m.visibleRows() {
		t.Errorf("cursor %d outside viewport [%d,%d)", m.cursor, m.top, m.top+m.visibleRows())
	}
}

// A refresh must not move the selection out from under the user, even when the
// row order changes.
func TestCursorFollowsSelectedPortAcrossRefresh(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	m = send(t, m, tea.KeyMsg{Type: tea.KeyDown}) // select 5432/postgres
	want := m.view[m.cursor].Key()

	reordered := []ports.Row{testRows()[2], testRows()[0], testRows()[1]}
	m = send(t, m, refreshMsg{rows: reordered, stats: ports.Stats{}})

	if got := m.view[m.cursor].Key(); got != want {
		t.Errorf("selection jumped from %s to %s after refresh", want, got)
	}
}

func TestCursorClampsWhenSelectedProcessDisappears(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	m = send(t, m, key("G"))
	m = send(t, m, refreshMsg{rows: testRows()[:1], stats: ports.Stats{}})

	if m.cursor != 0 {
		t.Errorf("cursor = %d, want 0 after the list shrank", m.cursor)
	}
	if len(strings.Split(m.View(), "\n")) != 30 {
		t.Error("frame height broke after the list shrank")
	}
}

func TestFilterNarrowsThenEscRestoresEverything(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})

	m = send(t, m, key("/"))
	if m.mode != modeFilter {
		t.Fatal("/ did not enter filter mode")
	}

	m = send(t, m, key("p"), key("o"), key("s"))
	if len(m.view) != 1 || m.view[0].Name != "postgres" {
		t.Fatalf("live filter kept %d rows, want just postgres", len(m.view))
	}

	m = send(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeNormal {
		t.Error("enter should apply the filter and leave filter mode")
	}

	m = send(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.filter != "" || len(m.view) != 3 {
		t.Errorf("esc should clear the filter, got %q with %d rows", m.filter, len(m.view))
	}
}

func TestFilterBackspaceWidensResults(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	m = send(t, m, key("/"), key("n"), key("o"), key("d"), key("e"))
	if len(m.view) != 1 {
		t.Fatalf("expected 1 match for \"node\", got %d", len(m.view))
	}
	m = send(t, m, tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace},
		tea.KeyMsg{Type: tea.KeyBackspace}, tea.KeyMsg{Type: tea.KeyBackspace})
	if len(m.view) != 3 {
		t.Errorf("clearing the filter should restore 3 rows, got %d", len(m.view))
	}
}

// Pressing c must only arm a prompt. Nothing may be signalled until the user
// confirms, and cancelling must leave the process alone.
func TestCloseRequiresConfirmation(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})

	m = send(t, m, key("c"))
	if m.mode != modeConfirm {
		t.Fatal("c did not arm the confirmation prompt")
	}
	if m.pending.PID != 46641 {
		t.Errorf("armed the wrong process: pid %d", m.pending.PID)
	}
	if !strings.Contains(m.View(), "Close") {
		t.Error("confirmation prompt is not visible in the frame")
	}

	m = send(t, m, key("n"))
	if m.mode != modeNormal {
		t.Error("n should dismiss the prompt")
	}
	if m.closing {
		t.Error("cancelling must not start a close")
	}
}

func TestClosePromptWarnsWhenTargetIsOwnTerminal(t *testing.T) {
	rows := testRows()
	rows[0].PID = 1 // stands in for a protected process
	m := newTestModel(t, 120, 30, rows, ports.Stats{})
	m = send(t, m, key("c"))

	if m.mode == modeConfirm {
		t.Error("pid 1 must never reach the confirmation prompt")
	}
	if !strings.Contains(m.View(), "launchd") {
		t.Error("expected an explanation for refusing pid 1")
	}
}

func TestSortCyclingUpdatesOrderAndLabel(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	if m.view[0].Port != 3000 {
		t.Fatalf("default sort should be by port, got %d first", m.view[0].Port)
	}

	m = send(t, m, key("s")) // port -> cpu, descending by default
	if m.sortKey != ports.SortCPU || !m.sortDesc {
		t.Fatalf("expected cpu descending, got %v desc=%v", m.sortKey.Label(), m.sortDesc)
	}
	if m.view[0].CPU != 63.2 {
		t.Errorf("cpu sort should lead with the busiest process, got %v", m.view[0].CPU)
	}

	m = send(t, m, key("S"))
	if m.view[0].CPU != 0.4 {
		t.Errorf("S should reverse the order, got %v first", m.view[0].CPU)
	}
}

func TestUDPToggleFlipsMode(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	if m.includeUDP {
		t.Fatal("UDP should be off by default")
	}
	m = send(t, m, key("u"))
	if !m.includeUDP {
		t.Error("u should enable UDP")
	}
	if !strings.Contains(m.View(), "TCP+UDP") {
		t.Error("title should reflect that UDP is included")
	}
}

func TestHelpOverlayOpensAndCloses(t *testing.T) {
	m := newTestModel(t, 120, 30, testRows(), ports.Stats{})
	m = send(t, m, key("?"))
	if m.mode != modeHelp {
		t.Fatal("? did not open help")
	}
	if !strings.Contains(m.View(), "SIGKILL") {
		t.Error("help should document the close behaviour")
	}
	m = send(t, m, key("x"))
	if m.mode != modeNormal {
		t.Error("any key should dismiss help")
	}
}

func TestDetailPanelShowsSelectedProcess(t *testing.T) {
	m := newTestModel(t, 140, 30, testRows(), ports.Stats{})
	m = send(t, m, key("d"))
	out := m.View()
	if !strings.Contains(out, "server.js") {
		t.Error("detail panel should show the full command of the selected row")
	}
	if !strings.Contains(out, "ppid 46640") {
		t.Error("detail panel should show the parent pid")
	}
}

func manyRows(n int) []ports.Row {
	rows := make([]ports.Row, n)
	for i := range rows {
		rows[i] = ports.Row{
			Port: 4000 + i, Proto: "TCP", Families: "4", Addr: "127.0.0.1",
			PID: 1000 + i, Name: "svc", User: "esnawy", Start: time.Now(),
		}
	}
	return rows
}
