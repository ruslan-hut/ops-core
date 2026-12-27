package mailer

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"sort"
	"strings"
	texttemplate "text/template"
)

// Template files live next to this Go package so they're versioned with the
// rest of the codebase and embedded at build time. Convention per template
// "<name>":
//
//   templates/<name>.subject.tmpl   plain-text subject line (text/template)
//   templates/<name>.html.tmpl      HTML body                (html/template)
//   templates/<name>.txt.tmpl       plain-text alternative   (text/template)
//
// All three are required.

const defaultTagline = "Задачі та процеси"

//go:embed templates/*.tmpl
var templateFS embed.FS

// Rendered is the output of a single template invocation.
type Rendered struct {
	Subject string
	HTML    string
	Text    string
}

// Renderer holds the parsed templates. Lookup is by base name.
type Renderer struct {
	subjects map[string]*texttemplate.Template
	html     map[string]*template.Template
	text     map[string]*texttemplate.Template
}

// NewRenderer parses the embedded templates. company is what they print under
// the OpsCore name ({{company}}); empty means a neutral tagline.
func NewRenderer(company string) (*Renderer, error) {
	if company = strings.TrimSpace(company); company == "" {
		company = defaultTagline
	}
	funcs := map[string]any{"company": func() string { return company }}
	r := &Renderer{
		subjects: map[string]*texttemplate.Template{},
		html:     map[string]*template.Template{},
		text:     map[string]*texttemplate.Template{},
	}

	entries, err := fs.ReadDir(templateFS, "templates")
	if err != nil {
		// No templates directory yet — keep the renderer empty rather than
		// failing boot. SendTemplate will surface a clear error when called.
		return r, nil
	}

	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		base, kind, ok := splitTemplateName(name)
		if !ok {
			continue
		}
		body, err := fs.ReadFile(templateFS, path.Join("templates", name))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		switch kind {
		case "subject":
			t, err := texttemplate.New(base + ".subject").Funcs(funcs).Parse(string(body))
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", name, err)
			}
			r.subjects[base] = t
		case "html":
			t, err := template.New(base + ".html").Funcs(funcs).Parse(string(body))
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", name, err)
			}
			r.html[base] = t
		case "txt":
			t, err := texttemplate.New(base + ".txt").Funcs(funcs).Parse(string(body))
			if err != nil {
				return nil, fmt.Errorf("parse %s: %w", name, err)
			}
			r.text[base] = t
		}
	}
	return r, nil
}

// Render executes template "name" with data and returns the rendered triple.
func (r *Renderer) Render(name string, data any) (Rendered, error) {
	subj, ok := r.subjects[name]
	if !ok {
		return Rendered{}, fmt.Errorf("template %q: missing subject", name)
	}
	htmlT, ok := r.html[name]
	if !ok {
		return Rendered{}, fmt.Errorf("template %q: missing html body", name)
	}
	textT, ok := r.text[name]
	if !ok {
		return Rendered{}, fmt.Errorf("template %q: missing text body", name)
	}

	var sb, hb, tb bytes.Buffer
	if err := subj.Execute(&sb, data); err != nil {
		return Rendered{}, fmt.Errorf("subject: %w", err)
	}
	if err := htmlT.Execute(&hb, data); err != nil {
		return Rendered{}, fmt.Errorf("html: %w", err)
	}
	if err := textT.Execute(&tb, data); err != nil {
		return Rendered{}, fmt.Errorf("text: %w", err)
	}
	return Rendered{
		Subject: strings.TrimSpace(sb.String()),
		HTML:    hb.String(),
		Text:    tb.String(),
	}, nil
}

// Names returns the loaded template base names (those with all three parts).
func (r *Renderer) Names() []string {
	out := make([]string, 0, len(r.subjects))
	for name := range r.subjects {
		if _, ok := r.html[name]; !ok {
			continue
		}
		if _, ok := r.text[name]; !ok {
			continue
		}
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// splitTemplateName parses "foo.html.tmpl" → ("foo", "html", true).
// Recognised kinds: subject, html, txt.
func splitTemplateName(name string) (base, kind string, ok bool) {
	if !strings.HasSuffix(name, ".tmpl") {
		return "", "", false
	}
	stem := strings.TrimSuffix(name, ".tmpl")
	idx := strings.LastIndex(stem, ".")
	if idx < 0 {
		return "", "", false
	}
	kind = stem[idx+1:]
	switch kind {
	case "subject", "html", "txt":
		return stem[:idx], kind, true
	}
	return "", "", false
}
