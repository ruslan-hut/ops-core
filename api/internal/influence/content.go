package influence

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ruslan-hut/ops-core/api/internal/httpx"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	ContentNew    TransferEntity = "contentNew"
	ContentOrders TransferEntity = "contentOrders"
	ContentTiktok TransferEntity = "contentTiktok"
)

type contentRow struct {
	ID            string   `json:"id,omitempty" bson:"_id,omitempty"`
	Name          string   `json:"name,omitempty" bson:"name,omitempty"`
	Sample        string   `json:"sample,omitempty" bson:"sample,omitempty"`
	SampleAt      string   `json:"sampleAt,omitempty" bson:"sampleAt,omitempty"`
	Nuances       string   `json:"nuances,omitempty" bson:"nuances,omitempty"`
	Pos           string   `json:"pos,omitempty" bson:"pos,omitempty"`
	Key           string   `json:"key,omitempty" bson:"key,omitempty"`
	NewID         string   `json:"newId,omitempty" bson:"newId,omitempty"`
	Date          string   `json:"date,omitempty" bson:"date,omitempty"`
	Status        string   `json:"status,omitempty" bson:"status,omitempty"`
	PaidAt        string   `json:"paidAt,omitempty" bson:"paidAt,omitempty"`
	TgSharedAt    string   `json:"tgSharedAt,omitempty" bson:"tgSharedAt,omitempty"`
	DriveSharedAt string   `json:"driveSharedAt,omitempty" bson:"driveSharedAt,omitempty"`
	Comment       string   `json:"comment,omitempty" bson:"comment,omitempty"`
	CreatedAt     string   `json:"createdAt,omitempty" bson:"createdAt,omitempty"`
	CreatedBy     string   `json:"createdBy,omitempty" bson:"createdBy,omitempty"`
	Src           string   `json:"src,omitempty" bson:"src,omitempty"`
	File          string   `json:"file,omitempty" bson:"file,omitempty"`
	OrderID       string   `json:"orderId,omitempty" bson:"orderId,omitempty"`
	MovedAt       string   `json:"movedAt,omitempty" bson:"movedAt,omitempty"`
	Types         []string `json:"types,omitempty" bson:"types,omitempty"`
	IsNew         bool     `json:"isNew,omitempty" bson:"isNew,omitempty"`
	TgShared      bool     `json:"tgShared,omitempty" bson:"tgShared,omitempty"`
	DriveShared   bool     `json:"driveShared,omitempty" bson:"driveShared,omitempty"`
	Sum           *float64 `json:"sum,omitempty" bson:"sum,omitempty"`
}

func (e TransferEntity) content() bool {
	return e == ContentNew || e == ContentOrders || e == ContentTiktok
}
func (r *Repo) contentList(e TransferEntity) *mongo.Collection {
	return r.db.Collection("influence_" + string(e))
}

func (h *Handler) ContentRoutes(r chi.Router) {
	r.Get("/influence/content", h.contentState)
	r.Get("/influence/content/catalog", h.contentCatalog)
	r.Post("/influence/content/new-file", h.contentFile)
	r.Post("/influence/content/{list}", h.contentWrite)
	r.Patch("/influence/content/{list}/{id}", h.contentWrite)
	r.Delete("/influence/content/{list}/{id}", h.contentWrite)
}

func (h *Handler) contentState(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	for _, e := range []TransferEntity{ContentNew, ContentOrders, ContentTiktok} {
		rows := []contentRow{}
		cur, err := h.repo.contentList(e).Find(r.Context(), bson.M{})
		if err == nil {
			err = cur.All(r.Context(), &rows)
		}
		if err != nil {
			contentError(w, err)
			return
		}
		out[string(e)] = rows
	}
	var file contentFileInfo
	err := h.repo.meta.FindOne(r.Context(), bson.M{"_id": "contentNewFile"}).Decode(&file)
	if err == nil {
		out["file"] = file
	} else if !errors.Is(err, mongo.ErrNoDocuments) {
		contentError(w, err)
		return
	}
	httpx.JSON(w, 200, out)
}

func (h *Handler) contentCatalog(w http.ResponseWriter, r *http.Request) {
	cur, err := h.repo.products.Find(r.Context(), bson.M{}, options.Find().SetProjection(bson.M{"name": 1, "code": 1, "article": 1, "retired": 1, "status": 1}))
	var rows = []struct {
		Ref     string `bson:"_id" json:"ref"`
		Name    string `bson:"name" json:"name"`
		Article string `bson:"article" json:"article,omitempty"`
		Code    string `bson:"code" json:"code,omitempty"`
		Retired bool   `bson:"retired" json:"retired,omitempty"`
		Status  string `bson:"status" json:"status,omitempty"`
	}{}
	if err == nil {
		err = cur.All(r.Context(), &rows)
	}
	if err != nil {
		contentError(w, err)
		return
	}
	httpx.JSON(w, 200, rows)
}

var errContentInvalid = errors.New("invalid content row")
var errContentMoved = errors.New("novelty already ordered")

func contentError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, mongo.ErrNoDocuments):
		httpx.Error(w, 404, "not_found", "row not found", nil)
	case errors.Is(err, errContentMoved):
		httpx.Error(w, 409, "already_ordered", err.Error(), nil)
	case errors.Is(err, errContentInvalid):
		httpx.Error(w, 422, "invalid_content", err.Error(), nil)
	default:
		httpx.Error(w, 500, "db_error", "content operation failed", nil)
	}
}

func contentDefaults(e TransferEntity, id string) contentRow {
	row := contentRow{ID: id}
	if e == ContentNew {
		row.Sample = "planned"
	} else {
		row.Status = "todo"
	}
	return row
}

func (c contentRow) valid(e TransferEntity) bool {
	if strings.TrimSpace(c.Name) == "" {
		return false
	}
	if e == ContentNew && !slices.Contains([]string{"planned", "ready"}, c.Sample) {
		return false
	}
	if e != ContentNew && !slices.Contains([]string{"todo", "ordered", "received"}, c.Status) {
		return false
	}
	for _, d := range []string{c.Date, c.SampleAt, c.PaidAt, c.TgSharedAt, c.DriveSharedAt} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return false
			}
		}
	}
	return true
}

type contentPatch map[string]json.RawMessage

func patchContent(row *contentRow, fields contentPatch, allowed string) error {
	for k := range fields {
		if !slices.Contains(strings.Fields(allowed), k) {
			return errContentInvalid
		}
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(data, row); err != nil {
		return errContentInvalid
	}
	return nil
}

// Orders own the link to the novelty. Removing or changing the product frees
// the novelty again, just as cnOrder does in the pult.
func (h *Handler) contentProduct(ctx context.Context, e TransferEntity, row *contentRow, pos string, adding bool, move bool) error {
	if id, ok := strings.CutPrefix(pos, "new:"); ok {
		var n contentRow
		if err := h.repo.contentList(ContentNew).FindOne(ctx, bson.M{"_id": id}).Decode(&n); err != nil {
			return err
		}
		if (!move && n.Sample != "ready") || (move && (e != ContentOrders || len(n.Types) == 0)) {
			return errContentInvalid
		}
		count, err := h.repo.contentList(ContentOrders).CountDocuments(ctx, bson.M{"newId": id, "_id": bson.M{"$ne": row.ID}})
		if err != nil {
			return err
		}
		if count > 0 {
			return errContentMoved
		}
		row.NewID, row.IsNew, row.Name, row.Key = id, true, n.Name, pos
		if adding {
			row.Types, row.Comment = n.Types, n.Nuances
		}
	} else {
		if move {
			return errContentInvalid
		}
		var p Product
		if err := h.repo.products.FindOne(ctx, bson.M{"_id": pos}).Decode(&p); err != nil {
			return err
		}
		row.NewID, row.IsNew, row.Name, row.Key = "", false, p.Name, p.Ref
	}
	row.Pos = pos
	return nil
}

func (h *Handler) contentWrite(w http.ResponseWriter, r *http.Request) {
	e := TransferEntity(chi.URLParam(r, "list"))
	if !e.content() {
		http.NotFound(w, r)
		return
	}
	ctx := r.Context()
	h.contentMu.Lock()
	defer h.contentMu.Unlock()
	coll := h.repo.contentList(e)
	id := chi.URLParam(r, "id")
	adding := r.Method == http.MethodPost
	if adding {
		id = uuid.NewString()
	}
	row := contentDefaults(e, id)
	filter := bson.M{"_id": id}
	if !adding {
		if err := coll.FindOne(ctx, filter).Decode(&row); err != nil {
			contentError(w, err)
			return
		}
		if r.Method == http.MethodDelete {
			if _, err := coll.DeleteOne(ctx, filter); err != nil {
				contentError(w, err)
				return
			}
			w.WriteHeader(204)
			return
		}
		if e == ContentNew {
			n, err := h.repo.contentList(ContentOrders).CountDocuments(ctx, bson.M{"newId": id})
			if err != nil {
				contentError(w, err)
				return
			}
			if n != 0 {
				contentError(w, errContentMoved)
				return
			}
		}
	}
	var patch contentPatch
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&patch); err != nil || patch == nil {
		contentError(w, errContentInvalid)
		return
	}
	allowed := "pos types date status sum paidAt tgShared tgSharedAt driveShared driveSharedAt comment"
	if e == ContentNew {
		allowed = "name sample sampleAt types nuances"
	}
	if err := patchContent(&row, patch, allowed); err != nil {
		contentError(w, err)
		return
	}
	if e != ContentNew && (adding || patch["pos"] != nil) {
		if err := h.contentProduct(ctx, e, &row, row.Pos, adding, r.URL.Query().Get("move") == "1"); err != nil {
			contentError(w, err)
			return
		}
	}
	if !row.valid(e) {
		contentError(w, errContentInvalid)
		return
	}
	if adding {
		row.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		row.CreatedBy = actor(r)
		if e == ContentNew {
			row.Src = "manual"
		}
		if _, err := coll.InsertOne(ctx, row); err != nil {
			contentError(w, err)
			return
		}
	} else if _, err := coll.ReplaceOne(ctx, filter, row); err != nil {
		contentError(w, err)
		return
	}
	httpx.JSON(w, 200, row)
}
