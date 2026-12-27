package auth

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var ErrNotFound = errors.New("user not found")

type Repo struct {
	coll *mongo.Collection
	// revoked lists refresh tokens signed out one by one; a TTL index drops
	// each when it would have expired anyway.
	revoked *mongo.Collection
}

func NewRepo(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("users"), revoked: db.Collection("revoked_refresh_tokens")}
}

// FindByEmail looks a user up by address, exact match first, then
// case-insensitively.
//
// The two-step exists because writes only started normalising to lowercase
// with the 1C integration, so the collection can still hold mixed-case
// addresses from before. Lowercasing the *query* alone would have made
// those rows unreachable and locked those people out; matching exactly
// first keeps them working, and the fallback fixes the long-standing bug
// where a mixed-case row could not be found by its lowercase form (which
// is what ForgotPassword and every 1C payload send).
//
// The fallback anchors the pattern and quotes the input, so an address
// containing regex metacharacters can't widen the match.
func (r *Repo) FindByEmail(ctx context.Context, email string) (User, error) {
	var u User
	err := r.coll.FindOne(ctx, bson.M{"email": email}).Decode(&u)
	if err == nil {
		return u, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return u, err
	}

	pattern := "^" + regexp.QuoteMeta(strings.TrimSpace(email)) + "$"
	err = r.coll.FindOne(ctx, bson.M{"email": bson.M{"$regex": pattern, "$options": "i"}}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, ErrNotFound
	}
	return u, err
}

// FindByOneCRef looks a user up by the identity 1C knows them by. Checked
// before email on sync so an address change updates the person rather than
// creating a duplicate.
func (r *Repo) FindByOneCRef(ctx context.Context, ref string) (User, error) {
	var u User
	if ref == "" {
		return u, ErrNotFound
	}
	err := r.coll.FindOne(ctx, bson.M{"onec_ref": ref}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, ErrNotFound
	}
	return u, err
}

// FindManyByOneCRef returns the users behind the given 1C refs. Refs with
// no user row are simply absent from the result — a dangling ref is
// reported by the org tree, not treated as an error here.
func (r *Repo) FindManyByOneCRef(ctx context.Context, refs []string) ([]User, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	cur, err := r.coll.Find(ctx, bson.M{"onec_ref": bson.M{"$in": refs}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]User, 0, len(refs))
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// OneCLink pairs an OpsCore address with the identity 1C knows it by.
type OneCLink struct {
	Ref   string
	Email string
	Name  string
	// NamePartsMissing — 1C has sent no first name or no surname for this
	// person, so their display name is whatever single string arrived. The
	// 1C health screen lists them; the fix is filling the fields in 1C.
	// Never set for someone who has left: there is nothing to fix there.
	NamePartsMissing bool
	// Inactive — the person has left (1C deleted them). Their link stays, but
	// they hold no position by design, so nothing about them is a 1C problem.
	Inactive bool
}

// OneCLinks returns every user that has a 1C ref, with their address.
//
// Feeds orgstructure.Resolver two things: the ref set, so it can report
// assignments pointing at people we don't have and people with no position;
// and the address index, so a task can be routed to its assignee's department
// without a database round-trip per create.
func (r *Repo) OneCLinks(ctx context.Context) ([]OneCLink, error) {
	cur, err := r.coll.Find(ctx,
		bson.M{"onec_ref": bson.M{"$gt": ""}},
		options.Find().SetProjection(bson.M{
			"onec_ref": 1, "email": 1, "name": 1, "first_name": 1, "last_name": 1, "account_state": 1,
		}),
	)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []struct {
		Ref       string `bson:"onec_ref"`
		Email     string `bson:"email"`
		Name      string `bson:"name"`
		FirstName string `bson:"first_name"`
		LastName  string `bson:"last_name"`
		State     string `bson:"account_state"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]OneCLink, 0, len(rows))
	for _, row := range rows {
		if row.Ref != "" {
			out = append(out, OneCLink{
				Ref: row.Ref, Email: row.Email, Name: row.Name,
				NamePartsMissing: row.State != AccountInactive && (row.FirstName == "" || row.LastName == ""),
				Inactive:         row.State == AccountInactive,
			})
		}
	}
	return out, nil
}

func (r *Repo) FindByID(ctx context.Context, id string) (User, error) {
	var u User
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, ErrNotFound
	}
	return u, err
}

// FindByTelegramChatID returns the user bound to chatID, or ErrNotFound.
// chatID is the stringified Telegram chat id (the same shape we store).
func (r *Repo) FindByTelegramChatID(ctx context.Context, chatID string) (User, error) {
	var u User
	err := r.coll.FindOne(ctx, bson.M{"telegram_chat_id": chatID}).Decode(&u)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return u, ErrNotFound
	}
	return u, err
}

func (r *Repo) List(ctx context.Context) ([]User, error) {
	cur, err := r.coll.Find(ctx, bson.M{})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := make([]User, 0)
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *Repo) Insert(ctx context.Context, u User) error {
	_, err := r.coll.InsertOne(ctx, u)
	return err
}

func (r *Repo) Update(ctx context.Context, id string, fields bson.M) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": fields})
	return err
}

// TouchSeen records that the person used the portal at `at`.
func (r *Repo) TouchSeen(ctx context.Context, id string, at time.Time) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": bson.M{"last_seen_at": at}})
	return err
}

// UpdateAndRevoke applies fields and ends every session the person has, in one
// write: a password can't change while the old sessions stay valid.
func (r *Repo) UpdateAndRevoke(ctx context.Context, id string, fields bson.M) error {
	update := bson.M{"$inc": bson.M{"session_version": 1}}
	if len(fields) > 0 {
		update["$set"] = fields
	}
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id}, update)
	return err
}

// RevokeRefresh signs out one refresh token until it would have expired.
func (r *Repo) RevokeRefresh(ctx context.Context, token string, expires time.Time) error {
	_, err := r.revoked.UpdateOne(ctx, bson.M{"_id": refreshDigest(token)},
		bson.M{"$set": bson.M{"expires_at": expires}}, options.UpdateOne().SetUpsert(true))
	return err
}

// RefreshRevoked reports whether a token was signed out. On a lookup failure the
// caller refuses the refresh: the client retries, and a revocation holds.
func (r *Repo) RefreshRevoked(ctx context.Context, token string) (bool, error) {
	err := r.revoked.FindOne(ctx, bson.M{"_id": refreshDigest(token)}).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return false, nil
	}
	return err == nil, err
}

// UnlinkChat clears telegram_chat_id on every user currently bound to chatID.
// Used before assigning the same chat to a different user so two user docs
// can't both claim the same Telegram chat.
func (r *Repo) UnlinkChat(ctx context.Context, chatID string) error {
	_, err := r.coll.UpdateMany(ctx,
		bson.M{"telegram_chat_id": chatID},
		bson.M{"$set": bson.M{"telegram_chat_id": "", "telegram_username": ""}},
	)
	return err
}

// PauseBlockedChat pauses every link to chatID that isn't already marked
// blocked and stamps it with at. It reports whether anything changed, so the
// caller logs the block once rather than on every refused message.
func (r *Repo) PauseBlockedChat(ctx context.Context, chatID string, at time.Time) (bool, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"telegram_chat_id": chatID, "telegram_blocked_at": nil},
		bson.M{"$set": bson.M{"telegram_paused": true, "telegram_blocked_at": at}},
	)
	if err != nil {
		return false, err
	}
	return res.ModifiedCount > 0, nil
}

// ResumeBlockedChat undoes PauseBlockedChat for chatID: the person wrote to
// the bot, so it can reach them again. A link paused by hand stays paused.
func (r *Repo) ResumeBlockedChat(ctx context.Context, chatID string) error {
	_, err := r.coll.UpdateMany(ctx,
		bson.M{"telegram_chat_id": chatID, "telegram_blocked_at": bson.M{"$ne": nil}},
		bson.M{"$set": bson.M{"telegram_paused": false}, "$unset": bson.M{"telegram_blocked_at": ""}},
	)
	return err
}

func (r *Repo) Delete(ctx context.Context, id string) error {
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
