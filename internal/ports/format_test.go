//go:build darwin

package ports

import (
	"testing"
	"time"
)

func TestFormatBytes(t *testing.T) {
	cases := map[uint64]string{
		0:          "0B",
		512:        "512B",
		1024:       "1K",
		1536:       "1.5K",
		19103744:   "18.2M",
		1073741824: "1G",
	}
	for in, want := range cases {
		if got := FormatBytes(in); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	cases := []struct {
		in   time.Duration
		want string
	}{
		{5 * time.Second, "5s"},
		{90 * time.Second, "1m30s"},
		{2*time.Hour + 5*time.Minute, "2h05m"},
		{50 * time.Hour, "2d02h"},
		{-time.Second, "0s"},
	}
	for _, c := range cases {
		if got := FormatDuration(c.in); got != c.want {
			t.Errorf("FormatDuration(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestFormatCPU(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{0.02, "<0.1"},
		{3.14, "3.1"},
		{42.7, "43"},
	}
	for _, c := range cases {
		if got := FormatCPU(c.in); got != c.want {
			t.Errorf("FormatCPU(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestTruncate(t *testing.T) {
	if got := Truncate("hello", 10); got != "hello" {
		t.Errorf("no-op truncate changed value: %q", got)
	}
	if got := Truncate("hello world", 8); got != "hello w…" {
		t.Errorf("Truncate = %q", got)
	}
	if got := Truncate("hello", 0); got != "" {
		t.Errorf("zero width should be empty, got %q", got)
	}
}

func TestJoinArgsQuotesOnlyWhenNeeded(t *testing.T) {
	got := joinArgs([]string{"/usr/bin/node", "--flag", "my file.js", ""})
	want := `/usr/bin/node --flag "my file.js" ""`
	if got != want {
		t.Errorf("joinArgs = %q, want %q", got, want)
	}
}

func sample() []Row {
	base := time.Now()
	return []Row{
		{Port: 8080, Proto: "TCP", PID: 300, Name: "zebra", CPU: 1, RSS: 100, Start: base.Add(-time.Hour)},
		{Port: 3000, Proto: "TCP", PID: 100, Name: "node", CPU: 50, RSS: 900, Start: base.Add(-time.Minute)},
		{Port: 5432, Proto: "TCP", PID: 200, Name: "postgres", CPU: 5, RSS: 500, Start: base.Add(-24 * time.Hour)},
	}
}

func TestSortRows(t *testing.T) {
	rows := sample()

	SortRows(rows, SortPort, false)
	if rows[0].Port != 3000 || rows[2].Port != 8080 {
		t.Errorf("port ascending wrong: %v", portsOf(rows))
	}

	SortRows(rows, SortCPU, true)
	if rows[0].CPU != 50 {
		t.Errorf("cpu descending should lead with 50, got %v", rows[0].CPU)
	}

	SortRows(rows, SortMem, true)
	if rows[0].RSS != 900 {
		t.Errorf("mem descending should lead with 900, got %v", rows[0].RSS)
	}

	// Ascending uptime means youngest first.
	SortRows(rows, SortUptime, false)
	if rows[0].Name != "node" {
		t.Errorf("uptime ascending should lead with the newest process, got %q", rows[0].Name)
	}

	SortRows(rows, SortName, false)
	if rows[0].Name != "node" || rows[2].Name != "zebra" {
		t.Errorf("name ascending wrong: %v", namesOf(rows))
	}
}

func TestSortKeyCycleIsClosed(t *testing.T) {
	k := SortPort
	seen := map[SortKey]bool{}
	for i := 0; i < 10; i++ {
		if seen[k] {
			if k != SortPort {
				t.Fatalf("cycle rejoined at %v rather than the start", k)
			}
			return
		}
		seen[k] = true
		k = k.Next()
	}
	t.Fatal("sort key cycle never wrapped")
}

func TestFilterMatchesAcrossFields(t *testing.T) {
	rows := sample()
	rows[0].User = "root"
	rows[1].Command = "/usr/bin/node server.js"

	if got := Filter(rows, "postgres"); len(got) != 1 || got[0].Port != 5432 {
		t.Errorf("name filter returned %d rows", len(got))
	}
	if got := Filter(rows, "3000"); len(got) != 1 || got[0].PID != 100 {
		t.Errorf("port filter returned %d rows", len(got))
	}
	if got := Filter(rows, "SERVER.JS"); len(got) != 1 {
		t.Errorf("command filter should be case-insensitive, got %d rows", len(got))
	}
	if got := Filter(rows, "root"); len(got) != 1 {
		t.Errorf("user filter returned %d rows", len(got))
	}
	if got := Filter(rows, ""); len(got) != len(rows) {
		t.Errorf("empty filter should pass everything through")
	}
	if got := Filter(rows, "nothing-matches-this"); len(got) != 0 {
		t.Errorf("expected no matches, got %d", len(got))
	}
}

func TestRowKeyDistinguishesPortsOfSameProcess(t *testing.T) {
	a := Row{PID: 1, Proto: "TCP", Port: 80}
	b := Row{PID: 1, Proto: "TCP", Port: 443}
	if a.Key() == b.Key() {
		t.Error("two ports on one pid must not share a key")
	}
}

func portsOf(rows []Row) []int {
	out := make([]int, len(rows))
	for i, r := range rows {
		out[i] = r.Port
	}
	return out
}

func namesOf(rows []Row) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.Name
	}
	return out
}
