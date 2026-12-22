// Package handoff reads and writes handoff files: markdown with YAML frontmatter,
// named <id>-<slug>.md.
package handoff

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

const (
	Pending  = "pending"
	Running  = "running"
	Done     = "done"
	Rejected = "rejected"
)

const template = `## Task

## Acceptance criteria

## Context / relevant files

## How to verify
`

type Handoff struct {
	ID           string   `yaml:"id"`
	Title        string   `yaml:"title"`
	Status       string   `yaml:"status"`
	TargetBranch string   `yaml:"target_branch"`
	DependsOn    []string `yaml:"depends_on,flow"`

	Path string `yaml:"-"` // file the handoff was loaded from
	Body string `yaml:"-"` // markdown after the frontmatter, kept as is
}

// Name returns "<id>-<slug>", the file name without .md. Worktree, branch and
// report names are built from it.
func (h *Handoff) Name() string {
	return strings.TrimSuffix(filepath.Base(h.Path), ".md")
}

// Num returns the number in the ID ("T12" gives 12), or -1 if it has none.
func (h *Handoff) Num() int {
	n, err := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(h.ID), "T"))
	if err != nil {
		return -1
	}
	return n
}

func Load(path string) (*Handoff, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return nil, fmt.Errorf("%s: missing frontmatter", path)
	}
	front, body, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		return nil, fmt.Errorf("%s: frontmatter is not closed", path)
	}
	h := &Handoff{Path: path, Body: string(body)}
	if err := yaml.Unmarshal(front, h); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return h, nil
}

// Save rewrites the frontmatter and keeps the body unchanged.
func (h *Handoff) Save() error {
	front, err := yaml.Marshal(h)
	if err != nil {
		return err
	}
	return os.WriteFile(h.Path, []byte("---\n"+string(front)+"---\n"+h.Body), 0o644)
}

// List loads every handoff in dir, sorted by ID number.
func List(dir string) ([]*Handoff, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, err
	}
	hs := make([]*Handoff, 0, len(paths))
	for _, p := range paths {
		h, err := Load(p)
		if err != nil {
			return nil, err
		}
		hs = append(hs, h)
	}
	sort.SliceStable(hs, func(i, j int) bool { return hs[i].Num() < hs[j].Num() })
	return hs, nil
}

// Find returns the handoff with the given ID, ignoring case.
func Find(dir, id string) (*Handoff, error) {
	hs, err := List(dir)
	if err != nil {
		return nil, err
	}
	for _, h := range hs {
		if strings.EqualFold(h.ID, id) {
			return h, nil
		}
	}
	return nil, fmt.Errorf("no handoff %s in %s", id, dir)
}

// Create writes a new pending handoff with the next free ID and empty sections.
func Create(dir, title, targetBranch string, dependsOn []string) (*Handoff, error) {
	slug := Slug(title)
	if slug == "" {
		return nil, errors.New("title must contain letters or digits")
	}
	hs, err := List(dir)
	if err != nil {
		return nil, err
	}
	next := 1
	if len(hs) > 0 {
		next = hs[len(hs)-1].Num() + 1
	}
	id := fmt.Sprintf("T%d", next)
	h := &Handoff{
		ID:           id,
		Title:        title,
		Status:       Pending,
		TargetBranch: targetBranch,
		DependsOn:    dependsOn,
		Path:         filepath.Join(dir, id+"-"+slug+".md"),
		Body:         template,
	}
	return h, h.Save()
}

// Slug turns a title into a short lowercase file name part: "Add tmux backend" gives "add-tmux-backend".
func Slug(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	slug := ""
	for _, w := range words {
		if slug != "" && len(slug)+1+len(w) > 40 {
			break
		}
		if slug != "" {
			slug += "-"
		}
		slug += w
	}
	return slug
}
