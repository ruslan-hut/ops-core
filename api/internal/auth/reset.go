package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// PasswordResetTTL is how long a reset link remains valid. Short on purpose:
// long enough for the user to switch tabs and copy the link, not long enough
// for a stolen email to remain useful for hours.
const PasswordResetTTL = 30 * time.Minute

// passwordResetTokenBytes is the size of the random secret part of the link.
// 256 bits — way more than collision-resistant for this scale.
const passwordResetTokenBytes = 32

// PasswordResetToken is a single-use credential for the forgot-password flow.
// Only the SHA-256 hash of the token is stored — the secret itself never lives
// in the DB, so a stolen Mongo backup cannot be used to forge reset links.
type PasswordResetToken struct {
	// ID is the SHA-256 hex of the secret token sent in the email.
	ID        string    `bson:"_id"`
	UserID    string    `bson:"user_id"`
	Email     string    `bson:"email"`
	ExpiresAt time.Time `bson:"expires_at"`
	CreatedAt time.Time `bson:"created_at"`
	UsedAt    time.Time `bson:"used_at,omitempty"`
}

var ErrResetTokenInvalid = errors.New("password reset token invalid")

type ResetRepo struct{ coll *mongo.Collection }

func NewResetRepo(db *mongo.Database) *ResetRepo {
	return &ResetRepo{coll: db.Collection("password_reset_tokens")}
}

// IssueResetToken inserts a fresh token row for a user and returns the secret
// token (which the caller must include in the email). The DB only sees the
// hash. Existing unused tokens for the same user are invalidated by marking
// them used — at most one live link per user at any time.
func (r *ResetRepo) Issue(ctx context.Context, userID, email string) (secret string, err error) {
	raw := make([]byte, passwordResetTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	secret = base64.RawURLEncoding.EncodeToString(raw)
	id := hashResetToken(secret)
	now := time.Now().UTC()

	// Invalidate prior live tokens for this user before issuing a new one.
	_, _ = r.coll.UpdateMany(ctx,
		bson.M{"user_id": userID, "used_at": bson.M{"$exists": false}, "expires_at": bson.M{"$gt": now}},
		bson.M{"$set": bson.M{"used_at": now}},
	)

	_, err = r.coll.InsertOne(ctx, PasswordResetToken{
		ID:        id,
		UserID:    userID,
		Email:     email,
		ExpiresAt: now.Add(PasswordResetTTL),
		CreatedAt: now,
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

// Consume validates the secret and atomically marks the token used.
// Returns the owning user id, or ErrResetTokenInvalid for any reason
// (not found / expired / already used) — callers must not differentiate.
func (r *ResetRepo) Consume(ctx context.Context, secret string) (userID string, err error) {
	id := hashResetToken(secret)
	now := time.Now().UTC()
	res := r.coll.FindOneAndUpdate(ctx,
		bson.M{
			"_id":        id,
			"used_at":    bson.M{"$exists": false},
			"expires_at": bson.M{"$gt": now},
		},
		bson.M{"$set": bson.M{"used_at": now}},
	)
	var tok PasswordResetToken
	if err := res.Decode(&tok); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return "", ErrResetTokenInvalid
		}
		return "", err
	}
	return tok.UserID, nil
}

func hashResetToken(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
