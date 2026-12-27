package mongox

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type Client struct {
	m  *mongo.Client
	DB *mongo.Database
}

// Connect dials Mongo and returns a Client. Caller must Disconnect.
func Connect(ctx context.Context, uri, dbName string) (*Client, error) {
	opts := options.Client().ApplyURI(uri).SetServerSelectionTimeout(5 * time.Second)
	m, err := mongo.Connect(opts)
	if err != nil {
		return nil, fmt.Errorf("mongo connect: %w", err)
	}
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := m.Ping(pctx, nil); err != nil {
		return nil, fmt.Errorf("mongo ping: %w", err)
	}
	return &Client{m: m, DB: m.Database(dbName)}, nil
}

func (c *Client) Disconnect(ctx context.Context) error {
	return c.m.Disconnect(ctx)
}

// Ping reports whether the server answers within ctx.
func (c *Client) Ping(ctx context.Context) error {
	return c.m.Ping(ctx, nil)
}
