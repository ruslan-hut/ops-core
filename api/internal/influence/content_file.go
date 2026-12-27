package influence

import (
	"bytes"
	"encoding/csv"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"github.com/xuri/excelize/v2"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type sampleCandidate struct {
	Name   string `json:"name"`
	Ready  bool   `json:"ready"`
	Exists bool   `json:"exists"`
}
type contentFileInfo struct {
	Name  string `json:"name"`
	Date  string `json:"date"`
	Count int    `json:"count"`
	Ready int    `json:"ready"`
}

var nameHeader = regexp.MustCompile("(?i)назв|наимен|найменув|товар|новинк|продукт|позиці|позици|name")
var statusHeader = regexp.MustCompile("(?i)статус|status|зраз|образ|стан|етап|этап|sample")
var sampleWord = regexp.MustCompile("(?i)зраз|образ|sample")
var readyWord = regexp.MustCompile("(?i)готов|ready")
var sampleYes = regexp.MustCompile("(?i)готов|ready|так|да|yes|✅|✔|^\\+$")
var readyStatus = regexp.MustCompile("(?i)(зраз|образ|sample).*(готов|ready)")

func sampleCandidates(filename string, data []byte) ([]sampleCandidate, error) {
	out := []sampleCandidate{}
	index := map[string]int{}
	sheet := func(title string, grid [][]string) {
		nameCol, statusCol, start := 0, -1, 0
		sampleCol := false
		for i, r := range grid[:min(30, len(grid))] {
			found := false
			for j, v := range r {
				if nameHeader.MatchString(v) {
					nameCol = j
					found = true
					break
				}
			}
			if !found {
				continue
			}
			start = i + 1
			for j, v := range r {
				if statusHeader.MatchString(v) {
					statusCol = j
					sampleCol = sampleWord.MatchString(v)
					break
				}
			}
			break
		}
		readySheet := sampleWord.MatchString(title) && readyWord.MatchString(title)
		for _, r := range grid[start:] {
			if nameCol >= len(r) {
				continue
			}
			name := strings.Join(strings.Fields(r[nameCol]), " ")
			key := strings.ToLower(name)
			if len([]rune(name)) < 2 || key == "разом" || key == "итого" || key == "всього" {
				continue
			}
			ready := readySheet
			if statusCol >= 0 && statusCol < len(r) {
				v := strings.TrimSpace(r[statusCol])
				ready = ready || (sampleCol && sampleYes.MatchString(v)) || (!sampleCol && readyStatus.MatchString(v))
			}
			if j, ok := index[key]; ok {
				out[j].Ready = out[j].Ready || ready
				continue
			}
			index[key] = len(out)
			chars := []rune(name)
			out = append(out, sampleCandidate{Name: string(chars[:min(160, len(chars))]), Ready: ready})
		}
	}
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".csv":
		data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
		reader := csv.NewReader(bytes.NewReader(data))
		reader.Comma = sniffSeparator(data)
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil {
			return nil, err
		}
		sheet("", rows)
	case ".xlsx":
		book, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 8 << 20})
		if err != nil {
			return nil, err
		}
		defer book.Close()
		for _, name := range book.GetSheetList() {
			rows, err := book.GetRows(name)
			if err != nil {
				return nil, err
			}
			sheet(name, rows)
		}
	default:
		return nil, errContentInvalid
	}
	return out, nil
}

func (h *Handler) contentFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxTransferBytes)
	file, header, err := r.FormFile("file")
	if err != nil {
		contentError(w, errContentInvalid)
		return
	}
	defer file.Close()
	day := r.FormValue("date")
	if _, err = time.Parse(time.DateOnly, day); err != nil {
		contentError(w, errContentInvalid)
		return
	}
	data, err := io.ReadAll(file)
	if err != nil {
		contentError(w, errContentInvalid)
		return
	}
	candidates, err := sampleCandidates(header.Filename, data)
	if err != nil || len(candidates) == 0 {
		contentError(w, errContentInvalid)
		return
	}
	h.contentMu.Lock()
	defer h.contentMu.Unlock()
	ctx := r.Context()
	coll := h.repo.contentList(ContentNew)
	cur, err := coll.Find(ctx, bson.M{})
	var old []contentRow
	if err == nil {
		err = cur.All(ctx, &old)
	}
	if err != nil {
		contentError(w, err)
		return
	}
	byName := map[string]contentRow{}
	for _, n := range old {
		byName[strings.ToLower(strings.TrimSpace(n.Name))] = n
	}
	apply := r.FormValue("commit") == "1"
	info := contentFileInfo{Name: header.Filename, Count: len(candidates), Date: day}
	added, upgraded := 0, 0
	for i, c := range candidates {
		if c.Ready {
			info.Ready++
		}
		n, found := byName[strings.ToLower(c.Name)]
		candidates[i].Exists = found
		if found && (!c.Ready || n.Sample == "ready") {
			continue
		}
		if !found {
			added++
			n = contentDefaults(ContentNew, uuid.NewString())
			n.Name = c.Name
			n.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			n.CreatedBy = actor(r)
			n.Src = "file"
			n.File = header.Filename
		} else {
			upgraded++
		}
		if c.Ready {
			n.Sample = "ready"
			n.SampleAt = day
		}
		byName[strings.ToLower(c.Name)] = n
		if apply {
			if _, err = coll.ReplaceOne(ctx, bson.M{"_id": n.ID}, n, options.Replace().SetUpsert(true)); err != nil {
				contentError(w, err)
				return
			}
		}
	}
	if apply {
		if _, err = h.repo.meta.ReplaceOne(ctx, bson.M{"_id": "contentNewFile"}, info, options.Replace().SetUpsert(true)); err != nil {
			contentError(w, err)
			return
		}
	}
	httpx.JSON(w, 200, map[string]any{"rows": candidates[:min(40, len(candidates))], "info": info, "added": added, "upgraded": upgraded})
}
