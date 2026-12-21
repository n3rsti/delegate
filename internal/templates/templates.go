// Package templates holds the default files that delegate init writes into a project:
// agent definitions, commit rules and prompts.
package templates

import (
	"embed"
	"io/fs"
)

//go:embed agents/*.md commit-rules.md
var files embed.FS

// FS returns the embedded default templates.
func FS() fs.FS { return files }
