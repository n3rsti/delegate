package config

import (
	"path/filepath"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	want := Default()
	want.DiffCommand = "lazygit"
	want.Agents["worker"] = Agent{Model: "provider/model"}
	if err := Save(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.DiffCommand != "lazygit" || got.Agents["worker"].Model != "provider/model" {
		t.Fatalf("round trip mismatch: %+v", got)
	}
}
