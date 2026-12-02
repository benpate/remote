package options

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/benpate/remote"
	"github.com/stretchr/testify/require"
)

// closeCounter is a response body that counts how often it is closed
type closeCounter struct {
	io.Reader
	closed int
}

// Close implements io.Closer
func (body *closeCounter) Close() error {
	body.closed++
	return nil
}

// TestTruncateResponse confirms that the option cuts a body off at the limit, passes a
// shorter body through whole, and still closes the real body
func TestTruncateResponse(t *testing.T) {

	tests := []struct {
		name     string
		maxBytes int64
		body     string
		expected string
	}{
		{name: "over the limit", maxBytes: 4, body: "abcdefgh", expected: "abcd"},
		{name: "at the limit", maxBytes: 8, body: "abcdefgh", expected: "abcdefgh"},
		{name: "under the limit", maxBytes: 100, body: "abcdefgh", expected: "abcdefgh"},
		{name: "empty body", maxBytes: 4, body: "", expected: ""},
		{name: "zero keeps nothing", maxBytes: 0, body: "abcdefgh", expected: ""},
		{name: "negative keeps nothing", maxBytes: -1, body: "abcdefgh", expected: ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {

			body := &closeCounter{Reader: strings.NewReader(test.body)}
			response := &http.Response{Body: body}

			require.NoError(t, TruncateResponse(test.maxBytes).AfterRequest(nil, response))

			read, err := io.ReadAll(response.Body)
			require.NoError(t, err)
			require.Equal(t, test.expected, string(read))

			require.NoError(t, response.Body.Close())
			require.Equal(t, 1, body.closed)
		})
	}
}

// TestTruncateResponse_NoBody confirms that a response with no body is left alone
func TestTruncateResponse_NoBody(t *testing.T) {

	response := &http.Response{}

	require.NoError(t, TruncateResponse(4).AfterRequest(nil, response))
	require.Nil(t, response.Body)
}

// TestTruncateResponse_Send confirms that a truncated response is a success with a short body,
// where MaxResponseSize alone reports the same response as an error
func TestTruncateResponse_Send(t *testing.T) {

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(strings.Repeat("x", 1000)))
	}))

	defer server.Close()

	// Truncated: the request succeeds, and the caller reads the first 10 bytes
	var truncated string

	err := remote.Get(server.URL).
		AllowPrivateIPs(true).
		With(TruncateResponse(10)).
		Result(&truncated).
		Send()

	require.NoError(t, err)
	require.Equal(t, strings.Repeat("x", 10), truncated)

	// Capped by the transaction alone: the same response is an error
	var capped string

	err = remote.Get(server.URL).
		AllowPrivateIPs(true).
		MaxResponseSize(10).
		Result(&capped).
		Send()

	require.Error(t, err)
}
