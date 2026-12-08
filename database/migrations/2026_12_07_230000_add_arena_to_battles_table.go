package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addArenaToBattlesTable records each battle's arena for the per-arena record. Every battle before
// it was fought in the forest.
func addArenaToBattlesTable(ctx context.Context) error {
	return schema.Alter(ctx, "battles", func(table *schema.Blueprint) {
		table.String("arena").Length(16).Default("forest")
	})
}
