package svcaccess

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Repo stores the services (`service_clients`), the grants
// (`service_grants`, `_id` = user|client) and the journal
// (`service_access_log`, kept a year).
type Repo struct {
	services *mongo.Collection
	grants   *mongo.Collection
	log      *mongo.Collection
}

// NewRepo binds the three collections.
func NewRepo(db *mongo.Database) *Repo {
	return &Repo{
		services: db.Collection("service_clients"),
		grants:   db.Collection("service_grants"),
		log:      db.Collection("service_access_log"),
	}
}

// Service returns one service by client_id.
func (r *Repo) Service(ctx context.Context, id string) (Service, error) {
	var s Service
	err := r.services.FindOne(ctx, bson.M{"_id": id}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Service{}, ErrNotFound
	}
	return s, err
}

// Services lists every service by name.
func (r *Repo) Services(ctx context.Context) ([]Service, error) {
	cur, err := r.services.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Service, 0)
	return out, cur.All(ctx, &out)
}

// CreateService inserts s; a taken id is ErrExists.
func (r *Repo) CreateService(ctx context.Context, s Service) error {
	_, err := r.services.InsertOne(ctx, s)
	if mongo.IsDuplicateKeyError(err) {
		return ErrExists
	}
	return err
}

// UpdateService sets fields on one service.
func (r *Repo) UpdateService(ctx context.Context, id string, fields bson.M) error {
	res, err := r.services.UpdateOne(ctx, bson.M{"_id": id}, bson.M{"$set": fields})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrNotFound
	}
	return nil
}

// Grant returns a person's grant to a service; ok is false when there is none.
func (r *Repo) Grant(ctx context.Context, userID, clientID string) (Grant, bool, error) {
	var g Grant
	err := r.grants.FindOne(ctx, bson.M{"_id": grantID(userID, clientID)}).Decode(&g)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return Grant{}, false, nil
	}
	return g, err == nil, err
}

// PutGrant writes a grant, replacing the person's role in the service.
func (r *Repo) PutGrant(ctx context.Context, g Grant) error {
	g.ID = grantID(g.UserID, g.ClientID)
	_, err := r.grants.ReplaceOne(ctx, bson.M{"_id": g.ID}, g, options.Replace().SetUpsert(true))
	return err
}

// DeleteGrant removes a grant; ok is false when there was none.
func (r *Repo) DeleteGrant(ctx context.Context, userID, clientID string) (bool, error) {
	res, err := r.grants.DeleteOne(ctx, bson.M{"_id": grantID(userID, clientID)})
	if err != nil {
		return false, err
	}
	return res.DeletedCount > 0, nil
}

// Grants lists the grants matching filter (by client_id and/or user_id).
func (r *Repo) Grants(ctx context.Context, clientID, userID string) ([]Grant, error) {
	q := bson.M{}
	if clientID != "" {
		q["client_id"] = clientID
	}
	if userID != "" {
		q["user_id"] = userID
	}
	cur, err := r.grants.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "granted_at", Value: 1}}))
	if err != nil {
		return nil, err
	}
	out := make([]Grant, 0)
	return out, cur.All(ctx, &out)
}

// CountGrants returns how many people hold each service, by client_id.
func (r *Repo) CountGrants(ctx context.Context) (map[string]int, error) {
	cur, err := r.grants.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.M{"_id": "$client_id", "n": bson.M{"$sum": 1}}}},
	})
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID string `bson:"_id"`
		N  int    `bson:"n"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make(map[string]int, len(rows))
	for _, row := range rows {
		out[row.ID] = row.N
	}
	return out, nil
}

// RoleInUse reports whether anyone holds role in the service.
func (r *Repo) RoleInUse(ctx context.Context, clientID, role string) (bool, error) {
	n, err := r.grants.CountDocuments(ctx, bson.M{"client_id": clientID, "role": role}, options.Count().SetLimit(1))
	return n > 0, err
}

// Record appends a journal row.
func (r *Repo) Record(ctx context.Context, e Event) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	_, err := r.log.InsertOne(ctx, e)
	return err
}

// Events reads the journal newest first, narrowed by service and/or person.
func (r *Repo) Events(ctx context.Context, clientID, userID string, limit int64) ([]Event, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := bson.M{}
	if clientID != "" {
		q["client_id"] = clientID
	}
	if userID != "" {
		q["user_id"] = userID
	}
	cur, err := r.log.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	out := make([]Event, 0)
	return out, cur.All(ctx, &out)
}
