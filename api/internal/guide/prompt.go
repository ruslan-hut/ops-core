package guide

import (
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"
)

// promptFile is the shipped Мозок instruction on disk, re-read when it
// changes. It is the fallback: an admin may override the text on the
// Integrations screen (Settings.Prompt), and the override wins. A missing
// or empty file is not fatal — the guide still runs on an override, and
// without either it answers that no instruction is set.
//
// The re-check is throttled so a chatty session does not stat the file on
// every question; a failed re-read keeps the last good text.
type promptFile struct {
	path string

	mu      sync.Mutex
	body    string
	mtime   time.Time
	checked time.Time
}

const promptRecheck = 30 * time.Second

func loadPrompt(path string) *promptFile {
	p := &promptFile{path: strings.TrimSpace(path)}
	if p.path == "" {
		slog.Warn("guide: no prompt file configured — the guide needs an instruction set on the Integrations screen")
		return p
	}
	p.reload(true)
	if p.body == "" {
		slog.Warn("guide: prompt file missing or empty — the guide needs an instruction set on the Integrations screen", "path", p.path)
	}
	return p
}

// reload re-reads the file when its mtime moved (or always, when forced).
// Callers hold mu, except the constructor.
func (p *promptFile) reload(force bool) {
	p.checked = time.Now()
	st, err := os.Stat(p.path)
	if err != nil || (!force && st.ModTime().Equal(p.mtime)) {
		return
	}
	b, err := os.ReadFile(p.path)
	if err != nil || len(strings.TrimSpace(string(b))) == 0 {
		return
	}
	p.body, p.mtime = string(b), st.ModTime()
}

// text is the shipped instruction ("" when there is no usable file).
func (p *promptFile) text() string {
	if p.path == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.checked) >= promptRecheck {
		p.reload(false)
	}
	return p.body
}
