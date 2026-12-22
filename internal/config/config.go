// Package config reads and writes .delegate/config.yaml.
package config

import (
	"os"

	"go.yaml.in/yaml/v3"
)

type Agent struct {
	Model string `yaml:"model"`
}

type Config struct {
	// DiffCommand runs in the worktree, right split. Empty runs the built-in
	// git status / git diff --stat loop.
	DiffCommand string           `yaml:"diff_command"`
	Agents      map[string]Agent `yaml:"agents"`
}

func Default() Config {
	return Config{Agents: map[string]Agent{}}
}

// Load reads the config at path. Fields missing from the file keep their defaults.
func Load(path string) (Config, error) {
	cfg := Default()
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}
	err = yaml.Unmarshal(data, &cfg)
	return cfg, err
}

func Save(path string, cfg Config) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
