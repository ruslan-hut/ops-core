package users

import "github.com/ruslan-hut/ops-core/api/internal/auth"

// The users module is just an admin-facing wrapper around the same `users` collection
// used by auth. We re-export the User type for handler clarity.
type User = auth.User
