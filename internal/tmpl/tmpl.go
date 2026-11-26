// Package tmpl holds the starter SLUICE.md files embedded in the binary.
package tmpl

import _ "embed"

// Starter is the project SLUICE.md written by `sluice init`.
//
//go:embed SLUICE.md
var Starter string

// GlobalStarter is the global SLUICE.md written by `sluice init --global`.
//
//go:embed SLUICE.global.md
var GlobalStarter string
