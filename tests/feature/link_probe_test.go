package feature_test

import (
	"strings"
	"testing"

	"app/tests"
)

func TestLinkProbeReportsTheRoundTripToThePeer(t *testing.T) {
	peer, _ := tests.Server(t, nil)
	client := tests.New(t)

	client.Command("link:probe --peer " + "ws" + strings.TrimPrefix(peer.URL, "http") + "/link/probe --pings 5").
		AssertSuccessful().
		AssertOutputContains("5 pings").
		AssertOutputContains("median")
}

func TestLinkProbeFailsWhenThePeerRefusesTheSecret(t *testing.T) {
	peer, _ := tests.Server(t, map[string]string{"ARENA_LINK_SECRET": "another-secret"})
	client := tests.New(t)

	client.Command("link:probe --peer " + "ws" + strings.TrimPrefix(peer.URL, "http") + "/link/probe --pings 1").
		AssertFailed()
}
