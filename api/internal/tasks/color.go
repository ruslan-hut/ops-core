package tasks

import "slices"

// Colors is the label palette a project (projects.Project.Color) or a task
// (Task.Color) may be marked with. A free-form colour is deliberately not
// accepted: every value here has a token pair in web/src/ui/tokens.css tuned
// for the light and the dark theme, so a mark can never land unreadable on one
// of them, and the board keeps a bounded set of hues however many projects
// exist. The brand accent is not in the list — a card wearing it would read as
// selected.
//
// Keep this list and web/src/ui/colors.ts in step: the names are the wire
// values and the client resolves them to tokens by name.
var Colors = []string{"slate", "blue", "teal", "green", "amber", "red", "violet", "pink"}

// ValidColor reports whether c is one of the palette colours. The empty string
// — unmarked — is not one; the handlers that allow clearing check for it
// themselves.
func ValidColor(c string) bool { return slices.Contains(Colors, c) }
