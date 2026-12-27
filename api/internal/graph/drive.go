package graph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"golang.org/x/oauth2/google"
)

// DriveFetcher pulls `graph.json` from one Google Drive folder with a
// service account (the folder is shared read-only with the account's
// address). Used on demand by the import preview — there is no polling:
// the portal owns the graph after import, the file is a delivery channel.
type DriveFetcher struct {
	folderID string
	creds    string // path to the service-account JSON
	name     string // file name inside the folder
	client   *http.Client
}

// NewDriveFetcher wires a fetcher; it reads the credentials lazily on the
// first call so a misconfigured path surfaces as a fetch error in the UI
// rather than at boot.
func NewDriveFetcher(folderID, credentialsFile string) *DriveFetcher {
	return &DriveFetcher{folderID: folderID, creds: credentialsFile, name: "graph.json"}
}

func (d *DriveFetcher) httpClient(ctx context.Context) (*http.Client, error) {
	if d.client != nil {
		return d.client, nil
	}
	raw, err := os.ReadFile(d.creds)
	if err != nil {
		return nil, fmt.Errorf("drive credentials: %w", err)
	}
	cfg, err := google.JWTConfigFromJSON(raw, "https://www.googleapis.com/auth/drive.readonly")
	if err != nil {
		return nil, fmt.Errorf("drive credentials: %w", err)
	}
	d.client = cfg.Client(ctx)
	d.client.Timeout = 60 * time.Second
	return d.client, nil
}

type driveList struct {
	Files []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		MD5          string `json:"md5Checksum"`
		ModifiedTime string `json:"modifiedTime"`
	} `json:"files"`
}

// Fetch finds the single `graph.json` in the folder and downloads it.
// Zero or several matches are errors — the procedure says one file, one
// name, the date lives inside.
func (d *DriveFetcher) Fetch(ctx context.Context) ([]byte, string, error) {
	if d.folderID == "" {
		return nil, "", errors.New("drive folder id is empty")
	}
	client, err := d.httpClient(ctx)
	if err != nil {
		return nil, "", err
	}
	q := fmt.Sprintf("name = '%s' and '%s' in parents and trashed = false", d.name, d.folderID)
	listURL := "https://www.googleapis.com/drive/v3/files?" + url.Values{
		"q":                         {q},
		"fields":                    {"files(id,name,md5Checksum,modifiedTime)"},
		"supportsAllDrives":         {"true"},
		"includeItemsFromAllDrives": {"true"},
	}.Encode()
	var list driveList
	if err := getJSON(ctx, client, listURL, &list); err != nil {
		return nil, "", fmt.Errorf("drive list: %w", err)
	}
	switch len(list.Files) {
	case 0:
		return nil, "", fmt.Errorf("no %s in the Drive folder (is it shared with the service account?)", d.name)
	case 1:
	default:
		return nil, "", fmt.Errorf("%d files named %s in the Drive folder; keep exactly one", len(list.Files), d.name)
	}
	f := list.Files[0]
	dl := "https://www.googleapis.com/drive/v3/files/" + url.PathEscape(f.ID) + "?alt=media&supportsAllDrives=true"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dl, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("drive download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", fmt.Errorf("drive download: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUploadBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("drive download: %w", err)
	}
	if len(data) > maxUploadBytes {
		return nil, "", errors.New("drive download: file exceeds 64 MiB")
	}
	return data, fmt.Sprintf("%s (Drive, modified %s)", f.Name, f.ModifiedTime), nil
}

func getJSON(ctx context.Context, client *http.Client, u string, v any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(v)
}
