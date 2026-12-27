package auth

import "strings"

// DisplayName is how OpsCore shows a person: first name, then surname —
// "Ксенія Артеменко", not 1C's "Артеменко Ксенія Андріївна". The patronymic is left
// out. Empty when neither part is known, so the caller can fall back to
// whatever single string it has.
//
// The one place that decides the order. Sync, the boot backfill and any
// hand edit of the parts all go through it, so the display form can't drift
// between paths.
func DisplayName(first, last string) string {
	parts := make([]string, 0, 2)
	for _, p := range []string{first, last} {
		if s := strings.TrimSpace(p); s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}

// SplitLegacyName recovers the parts from a name stored before they were kept
// separately: 1C-synced names were composed as "Прізвище Ім'я По батькові".
//
// Only the unambiguous three-word shape is split. Two words could be either
// order (an older Description-only row, or a hand-typed "Роман Хоменко"), and
// guessing wrong would swap someone's name on every screen — those wait for
// the next 1C push, which carries the parts explicitly.
func SplitLegacyName(full string) (last, first, middle string, ok bool) {
	words := strings.Fields(full)
	if len(words) != 3 {
		return "", "", "", false
	}
	return words[0], words[1], words[2], true
}
