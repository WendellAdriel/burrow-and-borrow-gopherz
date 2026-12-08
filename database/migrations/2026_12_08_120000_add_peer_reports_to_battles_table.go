package migrations

import (
	"context"

	"go.laravel.com/schema"
)

// addPeerReportsToBattlesTable keeps each Crustaceanz process's own totals with a battle, so a
// resumed battle adds them up again instead of losing those from before a restart.
func addPeerReportsToBattlesTable(ctx context.Context) error {
	return schema.Alter(ctx, "battles", func(table *schema.Blueprint) {
		table.JSONB("peer_reports").Nullable()
	})
}
