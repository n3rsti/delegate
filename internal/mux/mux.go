// Package mux opens and closes tabs in a terminal multiplexer. tmux is the only
// implementation.
package mux

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Multiplexer is what the commands need from a terminal multiplexer. Commands
// are argument vectors run without a shell, so they need no quoting.
type Multiplexer interface {
	// OpenTab opens a tab in the background running command in dir.
	OpenTab(name, dir string, command []string) error
	// SplitRight splits the tab and runs command in dir in the right pane.
	SplitRight(tab, dir string, command []string) error
	// CloseTab closes the tab. A tab that is already gone is not an error.
	CloseTab(name string) error
	// Attach shows the tab opened last to the user.
	Attach() error
}

// Tmux drives tmux through its CLI.
type Tmux struct {
	session string
	inside  bool   // running inside tmux, in session
	last    string // ID of the window opened last
}

// NewTmux uses the current session when running inside tmux, and otherwise a
// session called name, created on the first OpenTab if needed.
func NewTmux(name string) (*Tmux, error) {
	if os.Getenv("TMUX") == "" {
		// tmux does not allow . or : in session names.
		return &Tmux{session: strings.NewReplacer(".", "_", ":", "_").Replace(name)}, nil
	}
	out, err := run("display-message", "-p", "#S")
	if err != nil {
		return nil, err
	}
	return &Tmux{session: strings.TrimSpace(out), inside: true}, nil
}

func (t *Tmux) OpenTab(name, dir string, command []string) error {
	args := []string{"new-session", "-s", t.session}
	if t.inside || exec.Command("tmux", "has-session", "-t", "="+t.session).Run() == nil {
		args = []string{"new-window", "-t", "=" + t.session + ":"}
	}
	out, err := run(append(append(args, "-d", "-P", "-F", "#{window_id}", "-n", name, "-c", dir), command...)...)
	t.last = strings.TrimSpace(out)
	return err
}

func (t *Tmux) SplitRight(tab, dir string, command []string) error {
	_, err := run(append([]string{"split-window", "-h", "-d", "-t", t.window(tab), "-c", dir}, command...)...)
	return err
}

func (t *Tmux) CloseTab(name string) error {
	out, err := run("kill-window", "-t", t.window(name))
	if err != nil && (strings.Contains(out, "can't find") || strings.Contains(out, "no server running")) {
		return nil
	}
	return err
}

func (t *Tmux) Attach() error {
	if _, err := run("select-window", "-t", t.last); err != nil || t.inside {
		return err
	}
	cmd := exec.Command("tmux", "attach-session", "-t", "="+t.session)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// window returns an exact-match target for a window in the session.
func (t *Tmux) window(name string) string { return "=" + t.session + ":=" + name }

// run calls tmux and returns its combined output. tmux treats an argument
// ending in ";" as a command separator, so a trailing ";" is escaped.
func run(args ...string) (string, error) {
	for i, a := range args {
		if strings.HasSuffix(a, ";") {
			args[i] = a[:len(a)-1] + `\;`
		}
	}
	out, err := exec.Command("tmux", args...).CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("tmux %s: %v: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}
