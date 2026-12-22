package cli

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/n3rsti/delegate/internal/config"
)

// stubOpencode makes runOpencode answer with version and a fixed model list,
// where only b/two has variants.
func stubOpencode(t *testing.T, version string) {
	t.Helper()
	old := runOpencode
	runOpencode = func(_ string, args ...string) ([]byte, error) {
		if args[0] == "--version" {
			return []byte(version), nil
		}
		return []byte(`{"data":[
			{"providerID":"c","id":"three","variants":[]},
			{"providerID":"b","id":"two","variants":[{"id":"low","settings":{}},{"id":"high"}]},
			{"providerID":"a","id":"one"}]}`), nil
	}
	t.Cleanup(func() { runOpencode = old })
}

// runInit runs delegate init in dir and returns its output.
func runInit(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	t.Chdir(dir)
	cmd := NewRootCmd()
	var out bytes.Buffer
	cmd.SetArgs(append([]string{"init"}, args...))
	cmd.SetIn(strings.NewReader(stdin))
	cmd.SetOut(&out)
	if err := cmd.Execute(); err != nil {
		t.Fatalf("init: %v\n%s", err, out.String())
	}
	return out.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func newRepoDir(t *testing.T) string {
	t.Helper()
	tmp, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(tmp, "repo")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestInitNonInteractive(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	args := []string{"--yes", "--diff", "hunk", "--orchestrator-model", "a/one", "--worker-model", "b/two", "--researcher-model", "c/three"}
	runInit(t, root, "", args...)

	for _, d := range []string{".delegate/handoffs", ".delegate/reports"} {
		if fi, err := os.Stat(filepath.Join(root, d)); err != nil || !fi.IsDir() {
			t.Errorf("%s missing", d)
		}
	}
	excluded := func() {
		t.Helper()
		got := read(t, filepath.Join(root, ".git/info/exclude"))
		if strings.Count(got, "\n.delegate/\n") != 1 || strings.Count(got, "\n/.opencode/opencode.jsonc\n") != 1 {
			t.Errorf("exclude = %q", got)
		}
		if out := run(t, root, "status", "--porcelain", "-uall"); strings.Contains(out, "opencode.jsonc") || !strings.Contains(out, ".opencode/agents/worker.md") {
			t.Errorf("git status = %q", out)
		}
	}
	excluded()
	cfg, err := config.Load(filepath.Join(root, ".delegate/config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DiffCommand != "hunk" || cfg.Agents["worker"].Model != "b/two" {
		t.Errorf("config = %+v", cfg)
	}
	if !strings.HasPrefix(read(t, filepath.Join(root, ".delegate/commit-rules.md")), "# Commit rules") {
		t.Error("commit rules not written")
	}
	if got := read(t, filepath.Join(root, ".opencode/opencode.jsonc")); !strings.Contains(got, `"default_agent": "orchestrator"`) {
		t.Errorf(".opencode/opencode.jsonc = %q", got)
	}
	if got := read(t, filepath.Join(root+"-wt", "opencode.jsonc")); !strings.Contains(got, `"default_agent": "worker"`) {
		t.Errorf("wt opencode.jsonc = %q", got)
	}
	for name, model := range map[string]string{"orchestrator": "a/one", "worker": "b/two", "researcher": "c/three"} {
		if got := read(t, filepath.Join(root, ".opencode/agents", name+".md")); !strings.Contains(got, "\nmodel: "+model+"\n") {
			t.Errorf("%s agent has wrong model:\n%s", name, got)
		}
	}

	// A second run keeps existing files and does not duplicate the exclude entry.
	worker := filepath.Join(root, ".opencode/agents/worker.md")
	if err := os.WriteFile(worker, []byte("edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	runInit(t, root, "", args...)
	if read(t, worker) != "edited" {
		t.Error("second run overwrote worker.md without --force")
	}
	excluded()
	runInit(t, root, "", append(args, "--force")...)
	if read(t, worker) == "edited" {
		t.Error("--force did not overwrite worker.md")
	}
}

func TestInitWarnsAboutCommittedDefaultAgent(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	run(t, root, "init", "-q")
	args := []string{"--yes", "--orchestrator-model", "a/one", "--worker-model", "b/two", "--researcher-model", "c/three"}
	write := func(name, data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Untracked, or tracked without default_agent: no warning.
	write("opencode.jsonc", `{ "default_agent": "build" }`)
	write("opencode.json", `{ "model": "a/one" }`)
	run(t, root, "add", "opencode.json")
	if out := runInit(t, root, "", args...); strings.Contains(out, "warning") {
		t.Errorf("unexpected warning:\n%s", out)
	}
	run(t, root, "add", "opencode.jsonc")
	if out := runInit(t, root, "", args...); !strings.Contains(out, "warning: opencode.jsonc sets default_agent") || strings.Contains(out, "opencode.json sets") {
		t.Errorf("output:\n%s", out)
	}
}

func TestDefaultDiff(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	if got := defaultDiff(); got != "" {
		t.Errorf("defaultDiff() = %q, want the loop", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "hunk"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := defaultDiff(); got != "hunk" {
		t.Errorf("defaultDiff() = %q", got)
	}
}

func TestInitPrompts(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	cfgPath := filepath.Join(root, ".delegate/config.yaml")
	// diff: custom command; orchestrator: pick 3; worker: empty takes the
	// orchestrator's model; researcher: typed ID.
	runInit(t, root, "tig status\n3\n\nx/custom\n")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DiffCommand != "tig status" || cfg.Agents["orchestrator"].Model != "c/three" ||
		cfg.Agents["worker"].Model != "c/three" || cfg.Agents["researcher"].Model != "x/custom" {
		t.Errorf("config = %+v", cfg)
	}

	// Rerun: pick another orchestrator model but keep config.yaml and replace
	// the agent files. They must render the kept config's models.
	runInit(t, root, "\n1\n\n\nn\nn\nn\ny\ny\ny\nn\n")
	if got := read(t, filepath.Join(root, ".opencode/agents/orchestrator.md")); !strings.Contains(got, "\nmodel: c/three\n") {
		t.Errorf("orchestrator agent does not match kept config:\n%s", got)
	}
}

func TestInitRerunYesUsesConfig(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	runInit(t, root, "", "--yes", "--diff", "hunk", "--orchestrator-model", "a/one", "--worker-model", "b/two", "--researcher-model", "c/three")
	cfgPath := filepath.Join(root, ".delegate/config.yaml")
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Agents["worker"] = config.Agent{Model: "z/edited"}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	runInit(t, root, "", "--yes", "--force", "--researcher-model", "r/flag")
	cfg, err = config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DiffCommand != "hunk" || cfg.Agents["orchestrator"].Model != "a/one" ||
		cfg.Agents["worker"].Model != "z/edited" || cfg.Agents["researcher"].Model != "r/flag" {
		t.Errorf("config = %+v", cfg)
	}
	if got := read(t, filepath.Join(root, ".opencode/agents/worker.md")); !strings.Contains(got, "\nmodel: z/edited\n") {
		t.Errorf("worker agent:\n%s", got)
	}
}

func TestInitRejectsOldOpencode(t *testing.T) {
	stubOpencode(t, "1.14.0\n")
	t.Chdir(newRepoDir(t))
	cmd := NewRootCmd()
	cmd.SetArgs([]string{"init", "--yes"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "v2 or newer") {
		t.Fatalf("err = %v", err)
	}
}

// scriptedSelect stands in for the terminal picker: it answers by title (or
// keeps the starting choice) and records what each list started on.
type scriptedSelect struct {
	answers, starts map[string]string
	options         map[string][]string
}

// runInitTTY runs init in root as if stdin were a terminal.
func runInitTTY(t *testing.T, root string, answers map[string]string) *scriptedSelect {
	t.Helper()
	s := &scriptedSelect{answers: answers, starts: map[string]string{}, options: map[string][]string{}}
	c := &initCmd{force: true, models: map[string]*string{}, in: bufio.NewReader(strings.NewReader("")), out: io.Discard}
	c.selectFn = func(title string, options []string, def string) (string, error) {
		s.starts[title], s.options[title] = def, options
		if a, ok := answers[title]; ok {
			return a, nil
		}
		return def, nil
	}
	for _, name := range agentNames {
		c.models[name] = new(string)
	}
	if err := c.run(root); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestInitVariantPick(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	s := runInitTTY(t, root, map[string]string{
		"Diff command":             diffLoop,
		"Model for orchestrator":   "b/two",
		"Variant for orchestrator": "high",
		// worker starts on b/two and keeps the "default" variant
		"Model for researcher": "a/one",
	})
	if got := s.options["Variant for worker"]; !slices.Equal(got, []string{"default", "low", "high"}) {
		t.Errorf("worker variants = %q", got)
	}
	if s.starts["Model for worker"] != "b/two" || s.starts["Variant for worker"] != "default" {
		t.Errorf("worker starts = %q", s.starts)
	}
	if _, ok := s.starts["Variant for researcher"]; ok {
		t.Error("variant step shown for a model without variants")
	}
	cfg, err := config.Load(filepath.Join(root, ".delegate/config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DiffCommand != "" || cfg.Agents["orchestrator"].Model != "b/two#high" || cfg.Agents["worker"].Model != "b/two" || cfg.Agents["researcher"].Model != "a/one" {
		t.Errorf("config = %+v", cfg)
	}
	if got := read(t, filepath.Join(root, ".opencode/agents/orchestrator.md")); !strings.Contains(got, "\nmodel: b/two#high\n") {
		t.Errorf("orchestrator agent:\n%s", got)
	}
}

func TestInitRerunKeepsVariant(t *testing.T) {
	stubOpencode(t, "opencode v2.4.1\n")
	root := newRepoDir(t)
	runInit(t, root, "", "--yes", "--orchestrator-model", "a/one", "--worker-model", "b/two#low", "--researcher-model", "c/three")
	s := runInitTTY(t, root, nil)
	if s.starts["Model for worker"] != "b/two" || s.starts["Variant for worker"] != "low" {
		t.Errorf("worker starts = %q", s.starts)
	}
	cfg, err := config.Load(filepath.Join(root, ".delegate/config.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Agents["worker"].Model != "b/two#low" {
		t.Errorf("config = %+v", cfg)
	}
}
