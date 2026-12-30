package remote

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/benpate/derp"
	"github.com/benpate/redact"
	"github.com/stretchr/testify/require"
)

func TestBearCap_Valid(t *testing.T) {

	tx := Get("bear:?t=token123&u=http://target.com/path")
	require.NoError(t, tx.assembleBearCap())

	require.Equal(t, "http://target.com/path", tx.url)
	require.Equal(t, "Bearer token123", tx.header["Authorization"])
}

func TestBearCap_NotBearCap(t *testing.T) {

	// A normal URL is left untouched
	tx := Get("http://example.com")
	require.NoError(t, tx.assembleBearCap())
	require.Equal(t, "http://example.com", tx.url)
	require.Equal(t, "", tx.header["Authorization"])
}

func TestBearCap_MissingURL(t *testing.T) {
	tx := Get("bear:?t=token123")
	require.Error(t, tx.assembleBearCap())
}

func TestBearCap_MissingToken(t *testing.T) {
	tx := Get("bear:?u=http://target.com")
	require.Error(t, tx.assembleBearCap())
}

func TestBearCap_InvalidQuery(t *testing.T) {
	// A malformed query string fails to parse
	tx := Get("bear:?%zz")
	require.Error(t, tx.assembleBearCap())
}

// TestBearCap_ErrorsOmitToken asserts that a failed BearCap URL reports its parameter names, never
// the token.
func TestBearCap_ErrorsOmitToken(t *testing.T) {

	check := func(name string, bearCap string, want string) {
		t.Run(name, func(t *testing.T) {
			err := Get(bearCap).assembleBearCap()
			requireNoSecret(t, err, "SECRETTOKEN")
			require.Contains(t, errorJSON(t, err), want)
		})
	}

	check("missing URL", "bear:?t=SECRETTOKEN", "bear:?t="+redact.Placeholder)
	check("invalid query", "bear:?t=SECRETTOKEN&%zz", "bear:?t="+redact.Placeholder)
	check("empty token", "bear:?t=&u=http://SECRETTOKEN.example", "u="+redact.Placeholder)
}

// requireNoSecret fails when err reveals secret in its text or in its JSON form, which is what
// a reporter stores
func requireNoSecret(t *testing.T, err error, secret string) {
	t.Helper()
	require.Error(t, err)
	require.NotContains(t, err.Error(), secret)
	require.NotContains(t, errorJSON(t, err), secret)
}

// errorJSON returns err encoded as JSON, details included
func errorJSON(t *testing.T, err error) string {
	t.Helper()
	encoded, marshalErr := json.Marshal(err)
	require.NoError(t, marshalErr)
	return string(encoded)
}

// TestBearCap_TargetWithQuery verifies that Query adds to the query of the URL inside the BearCap
func TestBearCap_TargetWithQuery(t *testing.T) {
	tx := Get("bear:?t=token123&u=http%3A%2F%2Ftarget.com%2Fpath%3Ffoo%3D1").Query("bar", "2")
	require.NoError(t, tx.assembleBearCap())
	require.Equal(t, "http://target.com/path?foo=1&bar=2", tx.RequestURL())
}

// TestBearCap_SendReportsInvalid verifies that Send refuses a BearCap URL that names no target
func TestBearCap_SendReportsInvalid(t *testing.T) {
	err := Get("bear:?t=SECRETTOKEN").Send()
	requireNoSecret(t, err, "SECRETTOKEN")
	require.Equal(t, http.StatusInternalServerError, derp.ErrorCode(err))
}

// TestBearCap_ZeroValue verifies that a BearCap URL works on a Transaction that did not come from New
func TestBearCap_ZeroValue(t *testing.T) {

	var tx Transaction
	tx.Get("bear:?t=token&u=https://example.com/")

	require.NoError(t, tx.assembleBearCap())
	require.Equal(t, "https://example.com/", tx.url)
	require.Equal(t, "Bearer token", tx.header["Authorization"])
}
