package feature_test

import (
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
		AssertJSONPath("message", "one troop a second, try again shortly")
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
