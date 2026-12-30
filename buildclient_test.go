package remote

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/benpate/derp"
	"github.com/stretchr/testify/require"
)

func TestBuildClient_Timeout(t *testing.T) {
	require.Equal(t, time.Minute, New().buildClient().Timeout)
}

func TestBuildClient_WrapsGuardedBaseByDefault(t *testing.T) {
	// By default, the middleware receives the SSRF-hardened base transport as
	// "next" — so the guard always sits underneath any caller middleware.
	var gotNext http.RoundTripper

	New().WithRoundTripper(func(next http.RoundTripper) http.RoundTripper {
		gotNext = next
		return next
	}).buildClient()

	require.True(t, gotNext == safeTransport)
}

func TestBuildClient_WrapsUnguardedBaseWhenAllowed(t *testing.T) {
	// When private IPs are allowed, the base handed to middleware is the plain
	// (unguarded) shared transport.
	var gotNext http.RoundTripper

	New().AllowPrivateIPs(true).WithRoundTripper(func(next http.RoundTripper) http.RoundTripper {
		gotNext = next
		return next
	}).buildClient()

	require.True(t, gotNext == http.DefaultTransport)
}

func TestBuildClient_NoMiddlewareUsesBaseDirectly(t *testing.T) {
	require.True(t, New().buildClient().Transport == safeTransport)
}

// TestBuildClient_NilMiddlewareKeepsTheGuard verifies that middleware that returns nil cannot remove the private-IP guard
func TestBuildClient_NilMiddlewareKeepsTheGuard(t *testing.T) {

	var called atomic.Bool

	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		called.Store(true)
	}))
	t.Cleanup(server.Close)

	check := func(name string, transport http.RoundTripper) {
		t.Helper()

		wrap := func(http.RoundTripper) http.RoundTripper { return transport }
		require.True(t, New().WithRoundTripper(wrap).buildClient().Transport == safeTransport, name)

		err := Get(server.URL).WithRoundTripper(wrap).Send()
		require.True(t, derp.IsForbidden(err), name)
		require.False(t, called.Load(), name)
	}

	check("nil", nil)
	check("nil pointer", (*http.Transport)(nil))
	check("nil function", rtFunc(nil))
}
