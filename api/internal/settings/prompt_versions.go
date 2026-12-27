package settings

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Prompt version actions.
const (
	PromptSaved    = "saved"    // an admin saved an override (or restored an older one)
	PromptReverted = "reverted" // the override was dropped; the shipped file applies
)

// PromptVersion is one entry of the instruction's history
// (guide_prompt_versions). Every save keeps the full text, so any earlier
// version can be read back and restored; a revert keeps no text — what
// applied afterwards was the shipped file of that moment.
type PromptVersion struct {
	ID     string    `bson:"_id" json:"id"`
	At     time.Time `bson:"at" json:"at"`
	By     string    `bson:"by" json:"by"`
	Action string    `bson:"action" json:"action"`
	Text   string    `bson:"text,omitempty" json:"text,omitempty"`
	Bytes  int       `bson:"bytes" json:"bytes"`
	Note   string    `bson:"note,omitempty" json:"note,omitempty"`
	// RestoredFrom names the version this save copied, when it was a
	// restore rather than an edit.
	RestoredFrom string `bson:"restored_from,omitempty" json:"restoredFrom,omitempty"`
}

// ErrNoVersion — a version id that does not exist.
var ErrNoVersion = errors.New("settings: prompt version not found")

func newVersionID() (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "PV" + hex.EncodeToString(b), nil
}

func (s *Store) appendPromptVersion(ctx context.Context, v PromptVersion) error {
	id, err := newVersionID()
	if err != nil {
		return err
	}
	v.ID = id
	v.Bytes = len(v.Text)
	_, err = s.versions.InsertOne(ctx, v)
	return err
}

// ListPromptVersions pages the history newest first, without the texts.
func (s *Store) ListPromptVersions(ctx context.Context, offset, limit int) ([]PromptVersion, int64, error) {
	total, err := s.versions.CountDocuments(ctx, bson.M{})
	if err != nil {
		return nil, 0, err
	}
	cur, err := s.versions.Find(ctx, bson.M{}, options.Find().
		SetSort(bson.D{{Key: "at", Value: -1}}).
		SetSkip(int64(offset)).SetLimit(int64(limit)).
		SetProjection(bson.M{"text": 0}))
	if err != nil {
		return nil, 0, err
	}
	defer cur.Close(ctx)
	out := []PromptVersion{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// GetPromptVersion returns one entry with its text.
func (s *Store) GetPromptVersion(ctx context.Context, id string) (PromptVersion, error) {
	var v PromptVersion
	err := s.versions.FindOne(ctx, bson.M{"_id": id}).Decode(&v)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return v, ErrNoVersion
	}
	return v, err
}
