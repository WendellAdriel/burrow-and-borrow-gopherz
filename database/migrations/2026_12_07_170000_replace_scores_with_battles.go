package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// replaceScoresWithBattles drops the player hall of fame, which Total War has no players for, and
// creates the battle history. A battle's ID is its hour in Unix seconds.
func replaceScoresWithBattles(ctx context.Context) error {
	if err := schema.DropIfExists(ctx, "scores"); err != nil {
		return err
	}

	return schema.Create(ctx, "battles", func(table *schema.Blueprint) {
		table.BigInteger("id").Primary()
		table.Timestamp("started_at")
		table.Timestamp("ended_at").Nullable()
		table.String("status").Length(16).Index()
		table.String("winner").Length(16).Nullable()
		table.Integer("gopherz_kills")
		table.Integer("crustaceanz_kills")
		table.Boolean("partial")
		table.String("peer_process").Length(32)
		table.JSONB("stats")
		table.JSONB("timeline")
	})
}
