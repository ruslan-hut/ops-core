package bp

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/ruslan-hut/ops-core/api/internal/tasks"
)

// Candidate is a "we noticed N similar tasks across M departments — maybe this
// belongs in a BP" hint. Phase L4 — a Layer-3 generation trigger of the
// management methodology. Created by the daily detector,
// surfaced on the dashboard for admin/manager, dismissable.
type Candidate struct {
	ID              string   `bson:"_id"               json:"id"`
	TriggerKeywords []string `bson:"trigger_keywords"  json:"triggerKeywords"`
	SampleTaskIDs   []string `bson:"sample_task_ids"   json:"sampleTaskIds"`
	// SuggestedUnitID is the org unit owning most of the clustered tasks — a
	// starting point for the BP's owner list, not a decision.
	SuggestedUnitID string     `bson:"suggested_unit_id,omitempty" json:"suggestedUnitId,omitempty"`
	SampleTitles    []string   `bson:"sample_titles"     json:"sampleTitles"` // first ≤3 task titles for the dashboard hint
	CreatedAt       time.Time  `bson:"created_at"        json:"createdAt"`
	DismissedBy     string     `bson:"dismissed_by,omitempty" json:"dismissedBy,omitempty"`
	DismissedAt     *time.Time `bson:"dismissed_at,omitempty" json:"dismissedAt,omitempty"`
}

// VisibleTo is the candidate as a caller sees it: only the sample tasks
// canSee admits, with their titles. Titles follow the first ids in order
// (the detector writes them together), so they are filtered by the same ids.
func (c Candidate) VisibleTo(canSee func(taskID string) bool) Candidate {
	ids := make([]string, 0, len(c.SampleTaskIDs))
	titles := make([]string, 0, len(c.SampleTitles))
	for i, id := range c.SampleTaskIDs {
		if !canSee(id) {
			continue
		}
		ids = append(ids, id)
		if i < len(c.SampleTitles) {
			titles = append(titles, c.SampleTitles[i])
		}
	}
	c.SampleTaskIDs, c.SampleTitles = ids, titles
	return c
}

// CandidateRepo persists Candidate rows. The collection lives separately from
// `business_processes` so dashboard queries don't have to filter by status.
type CandidateRepo struct{ coll *mongo.Collection }

func NewCandidateRepo(db *mongo.Database) *CandidateRepo {
	return &CandidateRepo{coll: db.Collection("bp_candidates")}
}

// ErrCandidateNotFound is returned by Get / Dismiss when the row is missing.
var ErrCandidateNotFound = errors.New("bp candidate not found")

// Get returns a candidate by id. Dismissed candidates are treated as gone —
// the prefill flow shouldn't resurface a row a manager already discarded, and
// the dashboard list already filters them out.
func (r *CandidateRepo) Get(ctx context.Context, id string) (Candidate, error) {
	var c Candidate
	err := r.coll.FindOne(ctx, bson.M{
		"_id":          id,
		"dismissed_at": bson.M{"$exists": false},
	}).Decode(&c)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return c, ErrCandidateNotFound
	}
	return c, err
}

// ListOpen returns un-dismissed candidates newest-first, capped at `limit`
// (≤0 means no cap).
func (r *CandidateRepo) ListOpen(ctx context.Context, limit int) ([]Candidate, error) {
	opts := options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}})
	if limit > 0 {
		opts.SetLimit(int64(limit))
	}
	cur, err := r.coll.Find(ctx, bson.M{
		"dismissed_at": bson.M{"$exists": false},
	}, opts)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Dismiss flips the candidate to dismissed by `email` at `now`. Returns
// ErrCandidateNotFound when the row doesn't exist OR was already dismissed.
func (r *CandidateRepo) Dismiss(ctx context.Context, id, email string, now time.Time) error {
	res, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": id, "dismissed_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"dismissed_by": email, "dismissed_at": now}},
	)
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrCandidateNotFound
	}
	return nil
}

// keywordsHash collapses a sorted keyword set into a deterministic string.
// Used as the dedupe key — same set of triggers detected within the dedupe
// window produces the same hash and we skip the second insert.
func keywordsHash(kws []string) string {
	cp := make([]string, len(kws))
	copy(cp, kws)
	sort.Strings(cp)
	return strings.Join(cp, "|")
}

// HasRecentMatching reports whether an open or recently-dismissed candidate
// with the same keyword set already exists within `since`. Used by the
// detector to avoid re-firing the same hint every day.
func (r *CandidateRepo) HasRecentMatching(ctx context.Context, hash string, since time.Time) (bool, error) {
	cnt, err := r.coll.CountDocuments(ctx, bson.M{
		"keywords_hash": hash,
		"created_at":    bson.M{"$gte": since},
	})
	return cnt > 0, err
}

// insertWithHash is used by the detector — wraps Insert with the dedupe hash
// stored alongside the row so the next sweep can short-circuit.
func (r *CandidateRepo) insertWithHash(ctx context.Context, c Candidate, hash string) error {
	doc := bson.M{
		"_id":               c.ID,
		"trigger_keywords":  c.TriggerKeywords,
		"sample_task_ids":   c.SampleTaskIDs,
		"suggested_unit_id": c.SuggestedUnitID,
		"sample_titles":     c.SampleTitles,
		"created_at":        c.CreatedAt,
		"keywords_hash":     hash,
	}
	_, err := r.coll.InsertOne(ctx, doc)
	return err
}

// ─────────────────────────── detector ────────────────────────────

// Detector runs the daily keyword-clustering scan that produces Candidate
// rows. Call RunOnce from the cron suite. Safe to call when the deps are
// nil — degrades to a no-op.
type Detector struct {
	tasks      *tasks.Repo
	candidates *CandidateRepo
}

func NewDetector(t *tasks.Repo, c *CandidateRepo) *Detector {
	return &Detector{tasks: t, candidates: c}
}

// detectorWindow — how far back the scan looks. 60 days matches the
// methodology spec (a recurring pattern over two months is enough signal).
const detectorWindow = 60 * 24 * time.Hour

// dedupeWindow — within this many days, an identical keyword cluster is
// not re-emitted. 30d means once a hint has been raised the team has a
// month to act on it before we'd re-suggest it.
const dedupeWindow = 30 * 24 * time.Hour

// minClusterSize / minDistinctUnits — thresholds from the L4 spec. ≥3 tasks
// across ≥2 distinct owning units for a keyword to count as a cluster. Units
// rather than role codes: the point of the threshold is "this recurs across
// organisational boundaries", and the org tree is now what draws those.
const (
	minClusterSize    = 3
	minDistinctUnits  = 2
	maxKeywordsPerHit = 3
)

// RunOnce scans the last 60 days of tasks, clusters by keyword, and inserts
// Candidate rows for clusters that pass the thresholds and aren't already in
// the recent dedupe window. Idempotent within the dedupe window.
func (d *Detector) RunOnce(ctx context.Context, now time.Time) (int, error) {
	if d == nil || d.tasks == nil || d.candidates == nil {
		return 0, nil
	}
	all, err := d.tasks.List(ctx, tasks.Query{ExcludeRestricted: true})
	if err != nil {
		return 0, err
	}
	cutoff := now.Add(-detectorWindow)

	// keyword → []taskIdx (positions in `all`)
	kwIdx := map[string][]int{}
	for i, t := range all {
		if t.Status == tasks.StatusArchived {
			continue
		}
		if t.CreatedAt.Before(cutoff) {
			continue
		}
		hay := strings.ToLower(t.Title + " " + t.Why)
		seen := map[string]bool{}
		for _, w := range tokenise(hay) {
			if seen[w] {
				continue
			}
			seen[w] = true
			kwIdx[w] = append(kwIdx[w], i)
		}
	}

	// Build clusters that pass thresholds.
	clusters := make([]rawCluster, 0)
	for kw, idxs := range kwIdx {
		if len(idxs) < minClusterSize {
			continue
		}
		units := map[string]struct{}{}
		for _, i := range idxs {
			unit := all[i].UnitID
			if unit == "" {
				continue
			}
			units[unit] = struct{}{}
		}
		if len(units) < minDistinctUnits {
			continue
		}
		clusters = append(clusters, rawCluster{keyword: kw, idxs: idxs})
	}

	// Sort clusters by size desc so the strongest signal lands first if the
	// dedupe window prunes some downstream.
	sort.Slice(clusters, func(i, j int) bool {
		return len(clusters[i].idxs) > len(clusters[j].idxs)
	})

	// Group co-occurring keywords: if cluster A and cluster B share the same
	// task set (≥80%), merge them into one keyword group. Avoids emitting
	// "client" + "complaint" as two separate hints when they describe the
	// same handful of tasks.
	merged := mergeOverlapping(clusters)

	dedupeFloor := now.Add(-dedupeWindow)
	created := 0
	for _, m := range merged {
		// pick top-K keywords for the candidate label
		kws := m.keywords
		if len(kws) > maxKeywordsPerHit {
			kws = kws[:maxKeywordsPerHit]
		}
		hash := keywordsHash(kws)
		recent, err := d.candidates.HasRecentMatching(ctx, hash, dedupeFloor)
		if err != nil || recent {
			continue
		}

		titles := make([]string, 0, 3)
		ids := make([]string, 0, len(m.idxs))
		unitCount := map[string]int{}
		for _, i := range m.idxs {
			ids = append(ids, all[i].ID)
			if len(titles) < 3 {
				titles = append(titles, all[i].Title)
			}
			if u := all[i].UnitID; u != "" {
				unitCount[u]++
			}
		}
		// Suggest the unit carrying most of the cluster as the owner. Ties are
		// broken by unit id so the same task set always yields the same hint —
		// map iteration order would otherwise make the suggestion flap between
		// runs and look like new information.
		suggested := ""
		bestN := 0
		for u, n := range unitCount {
			if n > bestN || (n == bestN && u < suggested) {
				bestN, suggested = n, u
			}
		}

		c := Candidate{
			ID:              "bpc" + uuid.NewString(),
			TriggerKeywords: kws,
			SampleTaskIDs:   ids,
			SampleTitles:    titles,
			SuggestedUnitID: suggested,
			CreatedAt:       now,
		}
		if err := d.candidates.insertWithHash(ctx, c, hash); err != nil {
			return created, err
		}
		created++
	}
	return created, nil
}

// rawCluster is the per-keyword cluster before any keyword-merging step.
type rawCluster struct {
	keyword string
	idxs    []int
}

// mergedCluster is one detector hit: a set of keywords that all describe
// roughly the same task pool, plus the union of those tasks.
type mergedCluster struct {
	keywords []string
	idxs     []int
}

func mergeOverlapping(clusters []rawCluster) []mergedCluster {
	used := make([]bool, len(clusters))
	out := make([]mergedCluster, 0)
	for i, c := range clusters {
		if used[i] {
			continue
		}
		used[i] = true
		base := indexSet(c.idxs)
		mc := mergedCluster{keywords: []string{c.keyword}}
		for j := i + 1; j < len(clusters); j++ {
			if used[j] {
				continue
			}
			if overlapShare(base, clusters[j].idxs) >= 0.8 {
				used[j] = true
				mc.keywords = append(mc.keywords, clusters[j].keyword)
				// Union the secondary cluster's tasks into the merged set so
				// SampleTaskIDs / SampleTitles / suggested-zone counts cover
				// every task that triggered the merge, not just the primary
				// keyword's pool. The 80%-overlap gate keeps the union from
				// drifting too far from the original signal.
				for _, x := range clusters[j].idxs {
					base[x] = struct{}{}
				}
			}
		}
		mc.idxs = make([]int, 0, len(base))
		for x := range base {
			mc.idxs = append(mc.idxs, x)
		}
		sort.Ints(mc.idxs)
		out = append(out, mc)
	}
	return out
}

func indexSet(ids []int) map[int]struct{} {
	m := make(map[int]struct{}, len(ids))
	for _, x := range ids {
		m[x] = struct{}{}
	}
	return m
}

func overlapShare(base map[int]struct{}, other []int) float64 {
	if len(other) == 0 {
		return 0
	}
	hit := 0
	for _, x := range other {
		if _, ok := base[x]; ok {
			hit++
		}
	}
	denom := len(other)
	if len(base) > denom {
		denom = len(base)
	}
	return float64(hit) / float64(denom)
}

// stopWords keeps the keyword extractor honest. Mix of UA + EN common words —
// the team writes in both languages. Not exhaustive; the goal is "good enough
// for a hint", not a search engine. Generic verbs of operation work
// ("update", "make", "send", "зробити", "оновити") are included because they
// appear in nearly every task and would otherwise dominate every cluster.
var stopWords = map[string]bool{
	// EN
	"the": true, "and": true, "for": true, "with": true, "that": true,
	"this": true, "from": true, "what": true, "have": true, "into": true,
	"will": true, "task": true, "tasks": true, "make": true, "need": true,
	"needs": true, "your": true, "their": true, "them": true, "about": true,
	"after": true, "before": true, "should": true, "send": true, "update": true,
	"updates": true, "check": true, "create": true, "change": true, "review": true,
	"please": true, "todo": true, "work": true, "done": true, "next": true,
	// UA / RU (lowercased)
	"для": true, "що": true, "чтоб": true, "щоб": true, "або": true,
	"при": true, "коли": true, "якщо": true, "если": true, "буде": true,
	"треба": true, "нужно": true, "необхідно": true, "необходимо": true,
	"всех": true, "всі": true, "наш": true, "нам": true, "нас": true,
	"нею": true, "ним": true, "цей": true, "ця": true, "ці": true,
	"цього": true, "цю": true, "це": true, "что": true, "это": true,
	"задача": true, "задачі": true, "задачу": true, "завдання": true,
	"зробити": true, "зробив": true, "оновити": true, "створити": true,
	"перевірити": true, "відправити": true, "написати": true,
}

// tokenise splits a string into lowercased word tokens, dropping stopwords
// and anything shorter than 4 chars. Letters + digits only — punctuation is
// treated as a separator.
func tokenise(s string) []string {
	out := make([]string, 0, 16)
	var b strings.Builder
	flush := func() {
		w := b.String()
		b.Reset()
		if len([]rune(w)) < 4 {
			return
		}
		if stopWords[w] {
			return
		}
		out = append(out, w)
	}
	for _, r := range s {
		if isWordRune(r) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func isWordRune(r rune) bool {
	return (r >= 'a' && r <= 'z') ||
		(r >= '0' && r <= '9') ||
		// Cyrillic block (lowercase already because we ToLower'd the input)
		(r >= 'а' && r <= 'я') || r == 'ї' || r == 'і' || r == 'є' || r == 'ґ' || r == 'ё'
}
