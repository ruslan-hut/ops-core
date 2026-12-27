package projects

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/ruslan-hut/ops-core/api/internal/auth"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
)

// slugRe is a repository-name shape: letters, digits, . _ -, starting with
// a letter or digit.
var slugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

func validSlug(s string) bool { return slugRe.MatchString(s) }

// slugKey is the case-folded slug the unique index is on.
func slugKey(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

// maxLinks caps Project.Links — a few places a thing lives, not a
// bookmark list.
const maxLinks = 20

// initiativeOnly names the request fields a product does not have, as the
// client spells them. A product never completes, so it has no dates, no
// definition of done, no KPI or target metrics, and no parent product.
var initiativeOnly = []string{"startDate", "endDate", "successCriteria", "kpiBonus", "targetMetrics", "parentId"}

// initiativeOnlyBSON are the stored fields cleared when a project becomes
// a product.
var initiativeOnlyBSON = []string{"start_date", "end_date", "success_criteria", "kpi_bonus", "target_metrics", "parent_id"}

// cleanLinks trims labels and URLs, drops blank rows and rejects anything
// that is not an absolute http(s) URL. An empty label becomes the host.
func cleanLinks(in []Link) ([]Link, error) {
	out := make([]Link, 0, len(in))
	for _, l := range in {
		raw := strings.TrimSpace(l.URL)
		label := strings.TrimSpace(l.Label)
		if raw == "" && label == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, errors.New("links must be absolute http(s) URLs: " + raw)
		}
		if label == "" {
			label = u.Host
		}
		out = append(out, Link{Label: label, URL: raw})
	}
	if len(out) > maxLinks {
		return nil, errors.New("at most 20 links")
	}
	return out, nil
}

var (
	errParentNotFound   = errors.New("parent project not found")
	errParentNotProduct = errors.New("the parent must be a product")
	errParentSelf       = errors.New("a project can't be its own parent")
)

// checkParent validates an initiative's parent: an existing product other than
// the project itself, which the caller can see — a closed one they are outside
// of answers like a missing one. Empty means no parent. Returns the parent.
func (h *Handler) checkParent(ctx context.Context, c *httpx.Claims, selfID, parentID string) (Project, error) {
	if parentID == "" {
		return Project{}, nil
	}
	if parentID == selfID {
		return Project{}, errParentSelf
	}
	p, err := h.repo.Get(ctx, parentID)
	if errors.Is(err, ErrNotFound) || (err == nil && !auth.CanViewProject(c, p.Zone())) {
		return Project{}, errParentNotFound
	}
	if err != nil {
		return Project{}, err
	}
	if p.Kind != KindProduct {
		return Project{}, errParentNotProduct
	}
	return p, nil
}
