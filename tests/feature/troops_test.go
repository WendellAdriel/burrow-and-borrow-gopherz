package feature_test

import (
	"fmt"
	"net/http"
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestAViewerAddsAGopherOnceASecond(t *testing.T) {
	client := tests.New(t).WithIP("203.0.113.7").WithHeader("Origin", tests.ClientURL)

	client.Post("/troops", nil).
		AssertStatus(http.StatusCreated).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("faction", "gopherz")

	client.Post("/troops", nil).
		AssertStatus(http.StatusTooManyRequests).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("message", "wait before adding another grunt")
}

func TestGopherzRefusesTroopsPastItsCap(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"WAR_MAX_TROOPS": "1"}))

	client.WithIP("203.0.113.7").Post("/troops", nil).AssertStatus(http.StatusCreated)
	client.WithIP("203.0.113.8").Post("/troops", nil).
		AssertStatus(http.StatusConflict).
		AssertJSONPath("message", "Gopherz is at its cap of 1 troops")
}

func TestOtherSitesCannotAddTroops(t *testing.T) {
	tests.New(t).WithHeader("Origin", "https://evil.test").Post("/troops", nil).AssertStatus(http.StatusForbidden)
}

func TestAViewerChoosesTheClassOfTheirGopher(t *testing.T) {
	client := tests.New(t).WithIP("203.0.113.9").WithHeader("Origin", tests.ClientURL)

	client.Post("/troops?class=sniper", nil).
		AssertStatus(http.StatusCreated).
		AssertJSONPath("class", "sniper")
	client.Post("/troops?class=sniper", nil).
		AssertStatus(http.StatusTooManyRequests).
		AssertJSONPath("message", "wait before adding another sniper")
	client.Post("/troops", nil).
		AssertStatus(http.StatusCreated).
		AssertJSONPath("class", "grunt")
	client.Post("/troops?class=wizard", nil).
		AssertStatus(http.StatusUnprocessableEntity).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("message", "unknown class, use grunt, heavy, scout, sniper or medic")
}

func TestASideTakesAtMostTwentyHeavies(t *testing.T) {
	client := tests.New(t, laraveltest.Env(map[string]string{"WAR_MAX_TROOPS": "100"})).WithHeader("Origin", tests.ClientURL)

	for i := range 20 {
		client.WithIP(fmt.Sprintf("203.0.113.%d", i+1)).Post("/troops?class=heavy", nil).AssertStatus(http.StatusCreated)
	}
	client.WithIP("203.0.113.99").Post("/troops?class=heavy", nil).
		AssertStatus(http.StatusConflict).
		AssertHeader("Access-Control-Allow-Origin", tests.ClientURL).
		AssertJSONPath("message", "Gopherz already has its 20 heavies")
	client.WithIP("203.0.113.99").Post("/troops?class=", nil).
		AssertStatus(http.StatusCreated).
		AssertJSONPath("class", "grunt")
}
