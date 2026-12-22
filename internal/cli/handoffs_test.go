package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/n3rsti/delegate/internal/handoff"
	"github.com/n3rsti/delegate/internal/project"
)

func TestStatusOrder(t *testing.T) {
	p := project.New(t.TempDir())
	if err := os.MkdirAll(p.ReportsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hs := []*handoff.Handoff{
		{ID: "T1", Status: handoff.Done, Path: "T1-a.md"},
		{ID: "T2", Status: handoff.Pending, Path: "T2-b.md"},
		{ID: "T3", Status: handoff.Running, Path: "T3-c.md"},
		{ID: "T4", Status: handoff.Running, Path: "T4-d.md"},
		{ID: "T5", Status: handoff.Rejected, Path: "T5-e.md"},
		{ID: "T6", Status: handoff.Pending, Path: "T6-f.md"},
	}
	if err := os.WriteFile(p.Report("T4-d"), []byte("done"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	for line := range strings.Lines(formatStatus(p, hs)) {
		f := strings.Fields(line)
		got = append(got, f[0]+" "+strings.Join(f[1:], " "))
	}
	want := []string{"T4 report ready", "T3 running", "T2 pending", "T6 pending", "T1 done", "T5 rejected"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("got %q, want %q", got, want)
	}
}
