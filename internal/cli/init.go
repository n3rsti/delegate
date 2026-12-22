package cli

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/charmbracelet/huh"
	"github.com/n3rsti/delegate/internal/config"
	"github.com/n3rsti/delegate/internal/project"
	"github.com/n3rsti/delegate/internal/templates"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var agentNames = []string{"orchestrator", "worker", "researcher"}

// diffLoop stands for an empty diff_command: dispatch then runs its
// git status / git diff --stat loop.
const diffLoop = "git status loop"

var diffChoices = []string{"lazygit", "hunk", diffLoop}

// runOpencode runs the opencode binary in dir. Tests replace it so they do not need opencode.
var runOpencode = func(dir string, args ...string) ([]byte, error) {
	cmd := exec.Command("opencode", args...)
	cmd.Dir = dir
	return cmd.Output()
}

// listModels returns the variants of every model opencode knows, keyed by
// "provider/model". It must run in the project, outside one opencode returns no models.
func listModels(root string) (map[string][]string, error) {
	out, err := runOpencode(root, "api", "model.list")
	if err != nil {
		return nil, fmt.Errorf("opencode api model.list: %w", err)
	}
	var resp struct {
		Data []struct {
			ProviderID string
			ID         string
			Variants   []struct{ ID string }
		}
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, fmt.Errorf("opencode api model.list: %w", err)
	}
	if len(resp.Data) == 0 {
		return nil, errors.New("opencode api model.list returned no models")
	}
	models := map[string][]string{}
	for _, m := range resp.Data {
		var variants []string
		for _, v := range m.Variants {
			variants = append(variants, v.ID)
		}
		models[m.ProviderID+"/"+m.ID] = variants
	}
	return models, nil
}

// checkOpencode fails unless opencode is installed and at least version 2.
func checkOpencode() error {
	out, err := runOpencode("", "--version")
	if err != nil {
		return fmt.Errorf("opencode v2 or newer is required, `opencode --version` failed: %w", err)
	}
	f := strings.Fields(string(out))
	if len(f) > 0 {
		major, _, _ := strings.Cut(strings.TrimPrefix(f[len(f)-1], "v"), ".")
		if n, err := strconv.Atoi(major); err == nil && n >= 2 {
			return nil
		}
	}
	return fmt.Errorf("opencode v2 or newer is required, found %q", strings.TrimSpace(string(out)))
}

// defaultDiff returns lazygit or hunk if installed, else "" for the built-in loop.
func defaultDiff() string {
	for _, c := range diffChoices[:2] {
		if _, err := exec.LookPath(c); err == nil {
			return c
		}
	}
	return ""
}

type initCmd struct {
	yes, force bool
	// selectFn shows an interactive list; nil when stdin is not a terminal.
	selectFn func(title string, options []string, def string) (string, error)
	diff     string
	models   map[string]*string
	in       *bufio.Reader
	out      io.Writer
	created  []string
	kept     []string
}

// printf writes to the user. A failed write to the terminal is not worth stopping for.
func (c *initCmd) printf(format string, a ...any) { _, _ = fmt.Fprintf(c.out, format, a...) }

// ask prints a question and returns the trimmed answer.
func (c *initCmd) ask(question string) (string, error) {
	c.printf("%s", question)
	line, err := c.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		return "", fmt.Errorf("reading answer: %w", err)
	}
	return strings.TrimSpace(line), nil
}

// choose shows a numbered list and returns the picked entry or the typed text.
// An empty answer returns def, unless def is empty.
func (c *initCmd) choose(question string, options []string, def string) (string, error) {
	for i, o := range options {
		c.printf("  %d) %s\n", i+1, o)
	}
	if def != "" {
		question += fmt.Sprintf(" [%s]", def)
	}
	for {
		a, err := c.ask(question + ": ")
		if err != nil {
			return "", err
		}
		if n, err := strconv.Atoi(a); err == nil && n >= 1 && n <= len(options) {
			return options[n-1], nil
		}
		if a == "" {
			a = def
		}
		if a != "" {
			return a, nil
		}
	}
}

// huhSelect is the terminal list: type to filter, arrows to move, enter to pick.
func huhSelect(title string, options []string, def string) (string, error) {
	v := def
	// The filter line replaces the title, so the question goes in the description.
	err := huh.NewSelect[string]().Description(title + " (type to filter, arrows to move, enter to pick)").
		Options(huh.NewOptions(options...)...).Value(&v).Filtering(true).Height(min(len(options), 12) + 2).Run()
	return v, err
}

// pick asks for one of options, starting on def. On a terminal it shows a
// filterable list; otherwise it falls back to choose. With custom set, the list
// gets an entry for typing any value.
func (c *initCmd) pick(title string, options []string, def string, custom bool) (string, error) {
	if c.selectFn == nil {
		return c.choose(title+" (number or type one)", options, def)
	}
	if def != "" && !slices.Contains(options, def) {
		options = append([]string{def}, options...)
	}
	const other = "other (type a command)"
	if custom {
		options = append(slices.Clip(options), other)
	}
	v, err := c.selectFn(title, options, def)
	if err != nil {
		return "", err
	}
	if v == other {
		v = ""
		if err := huh.NewInput().Title(title).Value(&v).Run(); err != nil {
			return "", err
		}
		if v = strings.TrimSpace(v); v == "" {
			v = def
		}
	}
	c.printf("%s: %s\n", title, v)
	return v, nil
}

// pickModel asks for the model of one agent, as "provider/model" or
// "provider/model#variant". current is the agent's model from the config; without
// one the picker starts on the orchestrator's model (set first), but not on its variant.
// On a terminal a second list picks the variant, the plain prompt takes it typed.
func (c *initCmd) pickModel(name string, models map[string][]string, current, orchestrator string) (string, error) {
	ids := slices.Sorted(maps.Keys(models))
	def := current
	if def == "" {
		def, _, _ = strings.Cut(orchestrator, "#")
	}
	if c.selectFn == nil {
		return c.pick("Model for "+name, ids, def, false)
	}
	base, variant, _ := strings.Cut(def, "#")
	m, err := c.pick("Model for "+name, ids, base, false)
	if err != nil || len(models[m]) == 0 {
		return m, err
	}
	if !slices.Contains(models[m], variant) {
		variant = "default"
	}
	v, err := c.pick("Variant for "+name, append([]string{"default"}, models[m]...), variant, false)
	if v == "default" || err != nil {
		return m, err
	}
	return m + "#" + v, nil
}

// replace reports whether path may be written. An existing file is only
// replaced with --force or when the user agrees; with --yes it is kept.
func (c *initCmd) replace(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil && !c.force {
		ok := false
		if !c.yes {
			a, err := c.ask(path + " exists, overwrite? [y/N]: ")
			if err != nil {
				return false, err
			}
			ok = strings.EqualFold(a, "y")
		}
		if !ok {
			c.kept = append(c.kept, path)
			return false, nil
		}
	}
	c.created = append(c.created, path)
	return true, os.MkdirAll(filepath.Dir(path), 0o755)
}

func (c *initCmd) write(path string, data []byte) error {
	if ok, err := c.replace(path); !ok || err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func (c *initCmd) run(wd string) error {
	if err := checkOpencode(); err != nil {
		return err
	}
	p, err := project.Find(wd)
	if err != nil {
		if out, err := exec.Command("git", "-C", wd, "init").CombinedOutput(); err != nil {
			return fmt.Errorf("git init: %v\n%s", err, out)
		}
		if p, err = project.Find(wd); err != nil {
			return err
		}
	}
	for _, d := range []string{p.HandoffsDir, p.ReportsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// .opencode/opencode.jsonc makes the orchestrator the default agent in the
	// main repo only: excluded, it never reaches the worktrees.
	if err := exclude(p.Root, ".delegate/", "/.opencode/opencode.jsonc"); err != nil {
		return err
	}
	// A committed root config is in every worktree too and wins over
	// <repo>-wt/opencode.jsonc there.
	tracked, err := git(p.Root, "ls-files", "--", "opencode.json", "opencode.jsonc")
	if err != nil {
		return err
	}
	for _, f := range strings.Fields(tracked) {
		if data, err := os.ReadFile(filepath.Join(p.Root, f)); err == nil && bytes.Contains(data, []byte(`"default_agent"`)) {
			c.printf("warning: %s sets default_agent. It is committed, so it is in every worktree and\n"+
				"overrides %s: workers would not start as the worker agent.\n", f, filepath.Join(p.WorktreesDir, "opencode.jsonc"))
		}
	}

	// An existing config gives the defaults; flags still win.
	cfg, err := config.Load(p.ConfigPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err != nil {
		cfg.DiffCommand = defaultDiff()
	}
	if c.diff != "" {
		cfg.DiffCommand = c.diff
	} else if !c.yes {
		def := cmp.Or(cfg.DiffCommand, diffLoop)
		if cfg.DiffCommand, err = c.pick("Diff command", diffChoices, def, true); err != nil {
			return err
		}
		if cfg.DiffCommand == diffLoop {
			cfg.DiffCommand = ""
		}
	}
	var models map[string][]string
	for _, name := range agentNames {
		m := *c.models[name]
		if m == "" {
			m = cfg.Agents[name].Model
			if c.yes && m == "" {
				return fmt.Errorf("--%s-model is required with --yes when %s has no model for it", name, p.ConfigPath)
			}
			if !c.yes {
				if models == nil {
					if models, err = listModels(p.Root); err != nil {
						return err
					}
				}
				if m, err = c.pickModel(name, models, m, cfg.Agents["orchestrator"].Model); err != nil {
					return err
				}
			}
		}
		cfg.Agents[name] = config.Agent{Model: m}
	}

	// Agent files always render the models of the config that ends up on disk.
	ok, err := c.replace(p.ConfigPath)
	if err != nil {
		return err
	}
	if ok {
		err = config.Save(p.ConfigPath, cfg)
	} else {
		cfg, err = config.Load(p.ConfigPath)
	}
	if err != nil {
		return err
	}
	rules, err := fs.ReadFile(templates.FS(), "commit-rules.md")
	if err != nil {
		return err
	}
	if err := c.write(p.CommitRulesPath, rules); err != nil {
		return err
	}
	if err := c.write(filepath.Join(p.Root, ".opencode", "opencode.jsonc"), []byte("{ \"default_agent\": \"orchestrator\" }\n")); err != nil {
		return err
	}
	for _, name := range agentNames {
		tmpl, err := template.ParseFS(templates.FS(), "agents/"+name+".md")
		if err != nil {
			return err
		}
		var b bytes.Buffer
		if err := tmpl.Execute(&b, cfg.Agents[name]); err != nil {
			return err
		}
		if err := c.write(filepath.Join(p.Root, ".opencode", "agents", name+".md"), b.Bytes()); err != nil {
			return err
		}
	}
	if err := c.write(filepath.Join(p.WorktreesDir, "opencode.jsonc"), []byte("{ \"default_agent\": \"worker\" }\n")); err != nil {
		return err
	}

	for _, f := range c.created {
		c.printf("wrote %s\n", f)
	}
	for _, f := range c.kept {
		c.printf("kept  %s (exists, use --force to replace)\n", f)
	}
	c.printf("\nCommit .opencode/ so worktrees get the agents:\n  git -C %s add .opencode && git -C %s commit -m \"Add delegate agents\"\n", p.Root, p.Root)
	return nil
}

// exclude adds each pattern to .git/info/exclude unless it is already there.
func exclude(root string, patterns ...string) error {
	path := filepath.Join(root, ".git", "info", "exclude")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	lines := strings.Fields(string(data))
	for _, pat := range patterns {
		if !slices.Contains(lines, pat) {
			data = append(data, pat+"\n"...)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func newInitCmd() *cobra.Command {
	c := &initCmd{models: map[string]*string{}}
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Set up delegate in this repository (runs git init if needed)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			c.in, c.out = bufio.NewReader(cmd.InOrStdin()), cmd.OutOrStdout()
			if f, ok := cmd.InOrStdin().(*os.File); ok && term.IsTerminal(int(f.Fd())) {
				c.selectFn = huhSelect
			}
			return c.run(wd)
		},
	}
	f := cmd.Flags()
	f.BoolVarP(&c.yes, "yes", "y", false, "do not prompt: use flags and defaults, keep existing files")
	f.BoolVar(&c.force, "force", false, "overwrite existing files without asking")
	f.StringVar(&c.diff, "diff", "", "diff command run next to each worker (default: lazygit or hunk if installed, else a git status loop)")
	for _, name := range agentNames {
		c.models[name] = f.String(name+"-model", "", "model for the "+name+" agent")
	}
	return cmd
}
