// Package about holds Sluice's credits, shown by the CLI, the browser page and the manual.
//
// Sluice is developed by Harshit Singh Rathore and released under the MIT License.
package about

const (
	Developer = "Harshit Singh Rathore"
	LinkedIn  = "https://www.linkedin.com/in/harshit-singh-rathore-6a5395154/"
	GitHub    = "https://github.com/rathoreharshit1"
	License   = "MIT License"
	Copyright = "Copyright (c) 2026 Harshit Singh Rathore"

	// Repo is a sample address until the project is published; replace it with the real one.
	Repo = "https://github.com/rathoreharshit1/sluice"
)

// Credits is the plain-text credit block for terminal output.
const Credits = "Developed by " + Developer + "\n  LinkedIn: " + LinkedIn + "\n  GitHub:   " + GitHub +
	"\n" + Copyright + ". " + License + ".\n"
