// Package ent holds the schema of the gateway's own PostgreSQL database, vendordb (ns9-game-vendor).
// Run `go generate ./ent/...` after editing a schema.
package ent

//go:generate go run -mod=mod entgo.io/ent/cmd/ent generate --feature sql/upsert,sql/execquery --target ./vendordb ./vendordb/schema
