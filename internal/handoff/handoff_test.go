package handoff

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateNextIDAfterT9(t *testing.T) {
	dir := t.TempDir()
	for range 10 {
		if _, err := Create(dir, "Some task", "main", nil); err != nil {
			t.Fatal(err)
		}
	}
	h, err := Create(dir, "Add tmux backend!", "main", []string{"T1"})
	if err != nil {
		t.Fatal(err)
	}
	if h.ID != "T11" || filepath.Base(h.Path) != "T11-add-tmux-backend.md" {
		t.Fatalf("got %s at %s", h.ID, h.Path)
	}
	hs, err := List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if hs[8].ID != "T9" || hs[9].ID != "T10" || hs[10].ID != "T11" {
		t.Fatalf("bad order: %s %s %s", hs[8].ID, hs[9].ID, hs[10].ID)
	}
}

func TestSaveKeepsBody(t *testing.T) {
	path := filepath.Join(t.TempDir(), "T3-x.md")
	body := "## Task\n\nDo it.\n---\nnot frontmatter\n"
	if err := os.WriteFile(path, []byte("---\nid: T3\ntitle: x\nstatus: pending\n---\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	h.Status = Running
	if err := h.Save(); err != nil {
		t.Fatal(err)
	}
	h, err = Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != Running || h.Body != body {
		t.Fatalf("status %q body %q", h.Status, h.Body)
	}
}

func TestFindLowerCase(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(dir, "First", "main", nil); err != nil {
		t.Fatal(err)
	}
	h, err := Find(dir, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if h.Title != "First" {
		t.Fatalf("got %q", h.Title)
	}
}
