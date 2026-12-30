// Package ai is OpsCore's single gateway to the Anthropic API.
//
// Every feature that asks a model for something (today: the unpack
// suggestion on a task) goes through Service.Generate, which owns the
// things no feature should re-implement: the admin on/off switch, the API
// key (stored in app_settings, never sent to the browser), the model
// allow-list, per-user rate limiting, timeouts, error mapping and the usage
// log behind the admin statistics. Features own their prompt, their JSON
// schema and the validation of what comes back.
//
// The model only ever drafts. Nothing in this package writes to a business
// collection; a feature returns the draft to the client and a person saves
// it through the ordinary, permission-checked endpoint.
package ai

// Model is one entry of the allow-list. Prices are USD per million tokens,
// first-party API rates, used only to estimate spend in the admin stats.
type Model struct {
	ID            string  `json:"id"`
	Label         string  `json:"label"`
	InputPerMTok  float64 `json:"inputPerMTok"`
	OutputPerMTok float64 `json:"outputPerMTok"`
}

// Models is what the pickers offer, cheapest first. A request naming a model
// neither here nor in superseded is rejected, so a client can't pick an
// arbitrary (or arbitrarily expensive) one.
var Models = []Model{
	{ID: "claude-haiku-5-5", Label: "Claude Haiku 5.5", InputPerMTok: 0.10, OutputPerMTok: 0.50},
	{ID: "claude-sonnet-5-6", Label: "Claude Sonnet 5.6", InputPerMTok: 2.00, OutputPerMTok: 10.00},
	{ID: "claude-opus-5-6", Label: "Claude Opus 5.6", InputPerMTok: 4.00, OutputPerMTok: 20.00},
}

// superseded are models no longer offered but still served: a feature may
// stay pinned to one, and a stored setting naming one follows its successor
// (CurrentModel).
var superseded = []struct {
	Model
	successor string
}{
	{Model{ID: "claude-sonnet-5-5", Label: "Claude Sonnet 5.5", InputPerMTok: 2.00, OutputPerMTok: 10.00}, "claude-sonnet-5-6"},
	{Model{ID: "claude-opus-5-5", Label: "Claude Opus 5.5", InputPerMTok: 4.00, OutputPerMTok: 20.00}, "claude-opus-5-6"},
}

// DefaultModel applies until an admin picks one.
const DefaultModel = "claude-opus-5-6"

// CurrentModel maps a superseded model id to the one offered in its place;
// any other id comes back unchanged.
func CurrentModel(id string) string {
	for _, m := range superseded {
		if m.ID == id {
			return m.successor
		}
	}
	return id
}

// FindModel looks a model up in the allow-list, superseded ones included.
func FindModel(id string) (Model, bool) {
	for _, m := range Models {
		if m.ID == id {
			return m, true
		}
	}
	for _, m := range superseded {
		if m.ID == id {
			return m.Model, true
		}
	}
	return Model{}, false
}

// Cost estimates the USD cost of one call.
func (m Model) Cost(inputTokens, outputTokens int64) float64 {
	return float64(inputTokens)*m.InputPerMTok/1e6 + float64(outputTokens)*m.OutputPerMTok/1e6
}
