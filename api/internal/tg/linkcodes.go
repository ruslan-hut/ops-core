package tg

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// LinkCodeTTL is how long a verification code stays valid. Short on purpose:
// long enough to flip to email and copy a 6-digit number, not long enough to
// be useful if the message lingers in an unattended inbox.
const LinkCodeTTL = 10 * time.Minute

// LinkCodeMaxAttempts caps brute-force attempts against a single code. After
// this many wrong submissions the row is wiped and the user must request a
// fresh code by sending their email again.
const LinkCodeMaxAttempts = 5

const linkCodeDigits = 6

// LinkCodeIssuesPerDay caps how many codes one account may be sent per
// LinkCodeIssueWindow, across every chat and every fresh start. Without it a
// stranger who knows an email gets five guesses per code and can ask for
// codes without end.
const LinkCodeIssuesPerDay = 10

// LinkCodeIssueWindow is the window LinkCodeIssuesPerDay counts in.
const LinkCodeIssueWindow = 24 * time.Hour

// Delivery channels for a verification code. The chat picks one with an
// inline button after sending its email.
const (
	// DeliveryEmail mails the code to the account's address.
	DeliveryEmail = "email"
	// DeliveryPortal shows the code on the signed-in user's own OpsCore
	// page (/me). Proves the same thing as email — whoever types it into the
	// chat controls the account — without leaving the browser.
	DeliveryPortal = "portal"
)

// LinkCode is a pending Telegram-chat ↔ user verification.
//
// One row per chat at any time (chat_id is the primary key) — sending a new
// email overwrites the previous attempt for the same chat. The row is
// created when the email arrives (no code yet, Delivery empty) and gets its
// code once the chat picks a delivery channel.
//
// Only sha256(code) is stored for email delivery, so a leaked Mongo dump
// can't be used to forge verifications. Portal delivery has to keep the
// plaintext — the portal displays it — which is bounded by the 10-minute
// TTL index on expires_at.
//
// UserID is empty when the email matched no account. The row still exists
// so the chat sees the same buttons either way and can't enumerate
// accounts through the bot.
type LinkCode struct {
	ChatID     int64     `bson:"_id"`
	UserID     string    `bson:"user_id"`
	Email      string    `bson:"email"`
	Requester  string    `bson:"requester,omitempty"`
	Delivery   string    `bson:"delivery,omitempty"`
	CodeHash   string    `bson:"code_hash,omitempty"`
	PortalCode string    `bson:"portal_code,omitempty"`
	Attempts   int       `bson:"attempts"`
	ExpiresAt  time.Time `bson:"expires_at"`
	CreatedAt  time.Time `bson:"created_at"`
}

var (
	ErrLinkNoPending = errors.New("tg link: no pending verification for this chat")
	ErrLinkExpired   = errors.New("tg link: code expired")
	ErrLinkLocked    = errors.New("tg link: too many wrong attempts")
	ErrLinkBadCode   = errors.New("tg link: code does not match")
)

type LinkCodeRepo struct {
	coll   *mongo.Collection
	issues *mongo.Collection // codes sent per account (_id = user id), TTL on expires_at
}

func NewLinkCodeRepo(db *mongo.Database) *LinkCodeRepo {
	return &LinkCodeRepo{coll: db.Collection("tg_link_codes"), issues: db.Collection("tg_link_issues")}
}

// allowIssue counts one more code for userID and reports whether it stays
// within LinkCodeIssuesPerDay. The window starts with the first code; a
// window past its end (the TTL monitor runs once a minute) starts again.
func (r *LinkCodeRepo) allowIssue(ctx context.Context, userID string) (bool, error) {
	now := time.Now().UTC()
	var doc struct {
		N         int       `bson:"n"`
		ExpiresAt time.Time `bson:"expires_at"`
	}
	err := r.issues.FindOneAndUpdate(ctx, bson.M{"_id": userID},
		bson.M{"$inc": bson.M{"n": 1}, "$setOnInsert": bson.M{"expires_at": now.Add(LinkCodeIssueWindow)}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
	if err != nil {
		return false, err
	}
	if now.After(doc.ExpiresAt) {
		if _, err := r.issues.UpdateOne(ctx, bson.M{"_id": userID},
			bson.M{"$set": bson.M{"n": 1, "expires_at": now.Add(LinkCodeIssueWindow)}}); err != nil {
			return false, err
		}
		return true, nil
	}
	return doc.N <= LinkCodeIssuesPerDay, nil
}

// Prepare records that chatID claimed email and is about to choose where the
// code goes. Replaces any earlier attempt for the same chat. userID may be
// empty (unknown email) — see LinkCode.
func (r *LinkCodeRepo) Prepare(ctx context.Context, chatID int64, userID, email, requester string) error {
	if r == nil {
		return errors.New("tg link: repo not configured")
	}
	now := time.Now().UTC()
	doc := LinkCode{
		ChatID:    chatID,
		UserID:    userID,
		Email:     email,
		Requester: requester,
		ExpiresAt: now.Add(LinkCodeTTL),
		CreatedAt: now,
	}
	_, err := r.coll.ReplaceOne(ctx, bson.M{"_id": chatID}, doc, options.Replace().SetUpsert(true))
	return err
}

// Deliver generates a fresh 6-digit code for the chat's prepared row and
// records the chosen channel. Choosing again (e.g. email didn't arrive, try
// the portal) re-issues the code but keeps the original expiry and the wrong
// guesses already made, so neither button-mashing nor a new code buys more
// guesses. Every code counts against the account's LinkCodeIssuesPerDay;
// past it the answer is ErrLinkLocked.
//
// Returns the row and the plaintext code. For an unknown email the row has
// an empty UserID and no code is generated — the caller answers with the
// same wording as for a real account.
func (r *LinkCodeRepo) Deliver(ctx context.Context, chatID int64, delivery string) (LinkCode, string, error) {
	if r == nil {
		return LinkCode{}, "", ErrLinkNoPending
	}
	var row LinkCode
	if err := r.coll.FindOne(ctx, bson.M{"_id": chatID}).Decode(&row); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return LinkCode{}, "", ErrLinkNoPending
		}
		return LinkCode{}, "", err
	}
	if time.Now().UTC().After(row.ExpiresAt) {
		_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
		return LinkCode{}, "", ErrLinkExpired
	}
	if row.UserID == "" {
		return row, "", nil
	}
	if ok, err := r.allowIssue(ctx, row.UserID); err != nil {
		return LinkCode{}, "", err
	} else if !ok {
		_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
		return LinkCode{}, "", ErrLinkLocked
	}
	code, err := generateNumericCode(linkCodeDigits)
	if err != nil {
		return LinkCode{}, "", err
	}
	set := bson.M{
		"delivery":    delivery,
		"code_hash":   hashLinkCode(code),
		"portal_code": "",
	}
	if delivery == DeliveryPortal {
		set["portal_code"] = code
	}
	if _, err := r.coll.UpdateOne(ctx, bson.M{"_id": chatID}, bson.M{"$set": set}); err != nil {
		return LinkCode{}, "", err
	}
	row.Delivery = delivery
	return row, code, nil
}

// PortalCodesFor returns the live portal-delivered codes waiting for userID,
// newest first. Usually one; several when the user started from more than
// one chat — or when someone else typed their email, which is why each row
// carries the requesting Telegram account for the portal to show.
func (r *LinkCodeRepo) PortalCodesFor(ctx context.Context, userID string) ([]LinkCode, error) {
	if r == nil || userID == "" {
		return nil, nil
	}
	cur, err := r.coll.Find(ctx, bson.M{
		"user_id":    userID,
		"delivery":   DeliveryPortal,
		"expires_at": bson.M{"$gt": time.Now().UTC()},
		"attempts":   bson.M{"$lt": LinkCodeMaxAttempts},
	}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}))
	if err != nil {
		return nil, err
	}
	var out []LinkCode
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Verify consumes a pending code for chatID. On success the row is deleted
// and the linked (userID, email) is returned. On any failure the caller
// must show a coarse, non-distinguishing error so an attacker can't tell
// "wrong code" from "no pending" from "locked".
func (r *LinkCodeRepo) Verify(ctx context.Context, chatID int64, code string) (userID, email string, err error) {
	if r == nil {
		return "", "", ErrLinkNoPending
	}
	var row LinkCode
	if err := r.coll.FindOne(ctx, bson.M{"_id": chatID}).Decode(&row); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return "", "", ErrLinkNoPending
		}
		return "", "", err
	}
	if row.CodeHash == "" {
		// Email received but no delivery chosen yet — nothing to match.
		return "", "", ErrLinkNoPending
	}
	now := time.Now().UTC()
	if now.After(row.ExpiresAt) {
		_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
		return "", "", ErrLinkExpired
	}
	if row.Attempts >= LinkCodeMaxAttempts {
		_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
		return "", "", ErrLinkLocked
	}
	if row.CodeHash != hashLinkCode(code) {
		// Bump attempts; if we just hit the cap, wipe the row so the next
		// message gets ErrLinkLocked instead of another silent retry.
		newAttempts := row.Attempts + 1
		if newAttempts >= LinkCodeMaxAttempts {
			_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
			return "", "", ErrLinkLocked
		}
		_, _ = r.coll.UpdateOne(ctx, bson.M{"_id": chatID}, bson.M{"$set": bson.M{"attempts": newAttempts}})
		return "", "", ErrLinkBadCode
	}
	// Match — single-use, delete row.
	_, _ = r.coll.DeleteOne(ctx, bson.M{"_id": chatID})
	return row.UserID, row.Email, nil
}

// PendingFor reports whether the given chat has an unconsumed, unexpired
// verification waiting. Used by the message router to decide whether digits
// should be treated as a code.
func (r *LinkCodeRepo) PendingFor(ctx context.Context, chatID int64) bool {
	if r == nil {
		return false
	}
	var row LinkCode
	if err := r.coll.FindOne(ctx, bson.M{"_id": chatID}).Decode(&row); err != nil {
		return false
	}
	return row.CodeHash != "" && time.Now().UTC().Before(row.ExpiresAt) && row.Attempts < LinkCodeMaxAttempts
}

// Awaiting reports whether the chat sent an email and still has to pick a
// delivery channel. Lets the router nudge toward the buttons.
func (r *LinkCodeRepo) Awaiting(ctx context.Context, chatID int64) bool {
	if r == nil {
		return false
	}
	var row LinkCode
	if err := r.coll.FindOne(ctx, bson.M{"_id": chatID}).Decode(&row); err != nil {
		return false
	}
	return row.CodeHash == "" && time.Now().UTC().Before(row.ExpiresAt)
}

func generateNumericCode(n int) (string, error) {
	out := make([]byte, n)
	max := big.NewInt(10)
	for i := 0; i < n; i++ {
		v, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		out[i] = '0' + byte(v.Int64())
	}
	return string(out), nil
}

func hashLinkCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}
