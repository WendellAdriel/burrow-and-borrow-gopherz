package battles

import (
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/battles"
	"app/handlers/stats"
	"app/services"
)

// perPage is how many battles the history shows a page.
const perPage = 20

// Index lists finished battles, newest first, with the record on every arena.
func Index(r *web.Request) *web.Response {
	rows, err := db.Table("battles").WhereEq("status", "finished").OrderByDesc("id").
		SimplePaginate[battles.Row](r, r.Page(perPage))
	if err != nil {
		return withCORS(r, web.Fail(err))
	}

	records, err := battles.Records(r)
	if err != nil {
		return withCORS(r, web.Fail(err))
	}

	list := make([]battles.Summary, 0, len(rows.Items()))
	for _, row := range rows.Items() {
		list = append(list, row.Summary())
	}

	return withCORS(r, web.JSON(map[string]any{
		"battles": list, "arenas": records, "page": rows.CurrentPage(), "more": rows.HasMorePages(),
	}))
}

// Show returns one finished battle with its stats and timeline, or 404.
func Show(r *web.Request) *web.Response {
	id, err := r.PathInt("battle")
	if err != nil {
		return withCORS(r, web.Fail(err))
	}
	row, err := db.Table("battles").WhereEq("status", "finished").Find[battles.Row](r, id)
	if err != nil {
		return withCORS(r, web.Fail(err))
	}

	return withCORS(r, web.JSON(row.Detail()))
}

func withCORS(r *web.Request, response *web.Response) *web.Response {
	return response.
		WithHeader("Access-Control-Allow-Origin", stats.Origin(services.From(r.Context()).ClientURL)).
		WithHeader("Cache-Control", "no-store")
}
