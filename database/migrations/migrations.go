// Package migrations holds the application's database migrations.
// make:migration writes each one and adds it to All.
package migrations

import "go.laravel.com/db"

// All are the application's migrations, which migrate runs in name order.
var All = []db.Migration{
	{Name: "2026_12_07_120000_create_scores_table", Run: createScoresTable},
	{Name: "2026_12_07_170000_replace_scores_with_battles", Run: replaceScoresWithBattles},
	{Name: "2026_12_07_230000_add_arena_to_battles_table", Run: addArenaToBattlesTable},
	{Name: "2026_12_08_120000_add_peer_reports_to_battles_table", Run: addPeerReportsToBattlesTable},
}
