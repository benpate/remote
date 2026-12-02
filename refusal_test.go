package remote

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/benpate/derp"
	"github.com/stretchr/testify/require"
)

// TestSend_PrivateIPGuardRefusalIsForbidden verifies that a dial refused by the private-IP
// guard is reported as a 403, which no caller retries
func TestSend_PrivateIPGuardRefusalIsForbidden(t *testing.T) {

	handlerRan := false
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		handlerRan = true
	}))
	t.Cleanup(server.Close)

	// AllowPrivateIPs is left off, so the guard refuses the loopback server
	err := Get(server.URL).Send()

	require.Error(t, err)
	require.False(t, handlerRan)
	require.Equal(t, http.StatusForbidden, derp.ErrorCode(err))
	require.True(t, derp.IsClientError(err))
}

// TestPublicIPs_RefusalIsForbidden verifies the code of each address that the guard refuses
func TestPublicIPs_RefusalIsForbidden(t *testing.T) {

	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1"} {
		_, err := publicIPs(t.Context(), host)
		require.Error(t, err, "host=%s", host)
		require.True(t, derp.IsForbidden(err), "host=%s", host)
	}
}

// TestSend_RedirectOutsideAllowListIsForbidden verifies that a redirect to a host outside the
// allow-list is reported as a 403, and that the redirect is not followed
func TestSend_RedirectOutsideAllowListIsForbidden(t *testing.T) {

	otherRan := false
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		otherRan = true
	}))
	t.Cleanup(other.Close)

	// The two servers share a hostname and differ by port, so the entry must name the port
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		http.Redirect(writer, request, other.URL+"/inbox", http.StatusTemporaryRedirect)
	}))
	t.Cleanup(server.Close)

	err := Post(server.URL).
		AllowPrivateIPs(true).
		AllowHosts(server.Listener.Addr().String()).
		Body("signed").
		Send()

	require.Error(t, err)
	require.False(t, otherRan, "the body must not reach the other server")
	require.Equal(t, http.StatusForbidden, derp.ErrorCode(err))
}

// TestSend_TransportFailureIsAServerError verifies that a request that reached no server keeps
// its 500, so that a caller still retries it
func TestSend_TransportFailureIsAServerError(t *testing.T) {

	err := Get(unreachableURL).AllowPrivateIPs(true).Send()

	require.Error(t, err)
	require.Equal(t, http.StatusInternalServerError, derp.ErrorCode(err))
	require.False(t, derp.IsClientError(err))
}

// TestSend_TooManyRedirectsIsAServerError verifies that a redirect chain cut off at the cap
// keeps its 500
func TestSend_TooManyRedirectsIsAServerError(t *testing.T) {

	server := redirectServer(t, "/again")

	err := Get(server.URL).AllowPrivateIPs(true).Send()

	require.Error(t, err)
	require.Equal(t, http.StatusInternalServerError, derp.ErrorCode(err))
}
