package tasks

import "time"

// StatusAt is the status a task had at the instant at, read off its History:
// where the last move made by then took it, else where the first move started
// from, else current — what the backfill of the change logs' status uses.
func StatusAt(history []HistoryItem, current string, at time.Time) string {
	status := ""
	for _, h := range history {
		if h.At.After(at) {
			break
		}
		status = h.To
	}
	if status != "" {
		return status
	}
	for _, h := range history {
		if h.From != "" {
			return h.From
		}
		if h.At.After(at) {
			break
		}
	}
	return current
}
