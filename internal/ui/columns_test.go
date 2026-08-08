//go:build darwin

package ui

import "testing"

func widthOf(cols []sized) int {
	total := 0
	for _, c := range cols {
		total += c.width
	}
	if len(cols) > 1 {
		total += (len(cols) - 1) * colGap
	}
	return total
}

func titles(cols []sized) map[string]bool {
	set := make(map[string]bool, len(cols))
	for _, c := range cols {
		set[c.title] = true
	}
	return set
}

func TestLayoutNeverExceedsAvailableWidth(t *testing.T) {
	for w := 40; w <= 400; w += 7 {
		cols := layout(w)
		if got := widthOf(cols); got > w {
			t.Errorf("layout(%d) produced %d columns totalling %d", w, len(cols), got)
		}
	}
}

func TestLayoutUsesTheFullWidthWhenThereIsRoom(t *testing.T) {
	for _, w := range []int{100, 160, 240} {
		if got := widthOf(layout(w)); got != w {
			t.Errorf("layout(%d) filled %d — the command column should absorb the slack", w, got)
		}
	}
}

// Port and process name are the whole point of the tool, so they must survive
// any terminal size.
func TestEssentialColumnsAlwaysSurvive(t *testing.T) {
	for _, w := range []int{20, 30, 40, 60, 80, 200} {
		set := titles(layout(w))
		if !set["PORT"] || !set["PROCESS"] {
			t.Errorf("layout(%d) dropped an essential column: %v", w, set)
		}
	}
}

func TestNarrowTerminalsDropOptionalColumnsFirst(t *testing.T) {
	narrow := titles(layout(46))
	if narrow["COMMAND"] {
		t.Error("COMMAND should be the first column dropped when space is tight")
	}

	wide := titles(layout(200))
	for _, want := range []string{"PORT", "PROTO", "IP", "PID", "PROCESS", "USER", "CPU%", "MEM", "UPTIME", "ADDRESS", "COMMAND"} {
		if !wide[want] {
			t.Errorf("a 200-wide terminal should show %s", want)
		}
	}
}

func TestCellPadsAndAligns(t *testing.T) {
	if got := cell("80", 6, true); got != "    80" {
		t.Errorf("right-aligned cell = %q", got)
	}
	if got := cell("node", 6, false); got != "node  " {
		t.Errorf("left-aligned cell = %q", got)
	}
	if got := cell("verylongvalue", 6, false); got != "veryl…" {
		t.Errorf("overlong cell = %q", got)
	}
	if got := cell("x", 0, false); got != "" {
		t.Errorf("zero-width cell = %q", got)
	}
}
