package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

const miroAPIBase = "https://api.miro.com/v2"

// WarnNoPreview is returned when a Miro board carries no picture — the
// wizard's editor step offers a screenshot upload to fill the preview.
const WarnNoPreview = "no_preview"

// fetchMiro pulls board metadata + preview picture into a diagram
// document. Miro's REST API has no full board export on regular plans, so
// the "content" of a Miro import is deliberately the preview image + the
// external link — a solid diagram entity, not flattened text.
func (f *Fetcher) fetchMiro(ctx context.Context, boardID, rawURL string) (FetchResult, error) {
	if f.miroToken == "" {
		return FetchResult{}, ErrMiroNotConfigured
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		miroAPIBase+"/boards/"+url.PathEscape(boardID), nil)
	if err != nil {
		return FetchResult{}, err
	}
	req.Header.Set("Authorization", "Bearer "+f.miroToken)
	resp, err := f.client.Do(req)
	if err != nil {
		return FetchResult{}, fmt.Errorf("miro: %w", err)
	}
	defer resp.Body.Close()
	body, err := readCapped(resp.Body)
	if err != nil {
		return FetchResult{}, fmt.Errorf("miro: %w", err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized:
		// Board not visible to the token — same "not accessible" contract
		// as the other providers.
		return FetchResult{}, fmt.Errorf("%w: miro %d", ErrNotPublic, resp.StatusCode)
	default:
		return FetchResult{}, fmt.Errorf("miro: status %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var board struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		ViewLink    string `json:"viewLink"`
		Picture     struct {
			ImageURL string `json:"imageURL"`
		} `json:"picture"`
	}
	if err := json.Unmarshal(body, &board); err != nil {
		return FetchResult{}, fmt.Errorf("miro: %w", err)
	}

	boardURL := rawURL
	if board.ViewLink != "" {
		boardURL = board.ViewLink
	}
	res := FetchResult{Title: board.Name, Kind: KindDiagram, Raw: capRaw(string(body))}
	if board.Description != "" {
		res.Sections = append(res.Sections, Section{Type: SecP, Text: collapseSpace(board.Description)})
	}
	diagram := Section{Type: SecDiagram, Format: DiagramMiro, URL: boardURL}
	if board.Picture.ImageURL != "" {
		diagram.Src = board.Picture.ImageURL
	} else {
		res.Warnings = append(res.Warnings, WarnNoPreview)
	}
	res.Sections = append(res.Sections, diagram)
	return res, nil
}
