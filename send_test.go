package remote

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/benpate/derp"
	"github.com/stretchr/testify/require"
)

// jsonServer returns an httptest server that responds with the given status code
// and JSON body.
func jsonServer(statusCode int, body string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(ContentType, ContentTypeJSON)
		w.WriteHeader(statusCode)
		_, _ = w.Write([]byte(body))
	}))
}

func TestSend_Success(t *testing.T) {

	ts := jsonServer(200, `{"name":"Sarah","age":42}`)
	defer ts.Close()

	result := map[string]any{}
	err := Get(ts.URL).AllowPrivateIPs(true).Result(&result).Send()

	require.NoError(t, err)
	require.Equal(t, "Sarah", result["name"])
	require.Equal(t, float64(42), result["age"])
}

func TestSend_ErrorStatusWithFailureObject(t *testing.T) {

	ts := jsonServer(404, `{"error":"not found"}`)
	defer ts.Close()

	success := map[string]any{}
	failure := map[string]any{}

	err := Get(ts.URL).AllowPrivateIPs(true).Result(&success).Error(&failure).Send()

	require.Error(t, err)
	require.Equal(t, "not found", failure["error"])
}

func TestSend_ErrorStatusNoFailureObject(t *testing.T) {

	ts := jsonServer(500, `{"error":"boom"}`)
	defer ts.Close()

	err := Get(ts.URL).AllowPrivateIPs(true).Send()
	require.Error(t, err)
}

func TestSend_ErrorStatusBadFailureBody(t *testing.T) {

	// Error status with an unparseable body and a JSON failure target -> parse error
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set(ContentType, ContentTypeJSON)
		w.WriteHeader(400)
		_, _ = w.Write([]byte("not json"))
	}))
	defer ts.Close()

	failure := map[string]any{}
	err := Get(ts.URL).AllowPrivateIPs(true).Error(&failure).Send()
	require.Error(t, err)
}

func TestSend_InvalidURL(t *testing.T) {
	err := Get("not a valid url").Send()
	require.Error(t, err)
}

func TestSend_NetworkError(t *testing.T) {
	// A well-formed URL pointing at a closed port produces a transport error
	err := Get("http://127.0.0.1:0").AllowPrivateIPs(true).Send()
	require.Error(t, err)
}

func TestSend_BeforeRequestError(t *testing.T) {

	ts := jsonServer(200, `{}`)
	defer ts.Close()

	option := Option{
		BeforeRequest: func(*Transaction) error {
			return errSendTest
		},
	}

	err := Get(ts.URL).AllowPrivateIPs(true).With(option).Send()
	require.Error(t, err)
}

func TestSend_AfterRequestError(t *testing.T) {

	ts := jsonServer(200, `{}`)
	defer ts.Close()

	option := Option{
		AfterRequest: func(*Transaction, *http.Response) error {
			return errSendTest
		},
	}

	err := Get(ts.URL).AllowPrivateIPs(true).With(option).Send()
	require.Error(t, err)
}

func TestSend_ModifyRequestReplacesResponse(t *testing.T) {

	// A ModifyRequest option that returns a response short-circuits the network call.
	// We point at a closed port to prove the network is never touched.
	called := false
	option := Option{
		ModifyRequest: func(_ *Transaction, _ *http.Request) (*http.Response, error) {
			called = true
			return &http.Response{
				StatusCode: 200,
				Header:     http.Header{ContentType: []string{ContentTypeJSON}},
				Body:       io.NopCloser(strings.NewReader(`{"replaced":true}`)),
			}, nil
		},
	}

	result := map[string]any{}
	err := Get("http://127.0.0.1:0").AllowPrivateIPs(true).With(option).Result(&result).Send()

	require.NoError(t, err)
	require.True(t, called)
	require.Equal(t, true, result["replaced"])
}

// TestSend_ModifyRequestError verifies that a request refused by ModifyRequest is never sent,
// and that the refusal reaches no later option, no AfterRequest hook, and no OnError hook
func TestSend_ModifyRequestError(t *testing.T) {

	requests := 0
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		requests++
	}))
	defer ts.Close()

	var afterRequest, onError, laterOption bool

	refuse := Option{
		ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
			return nil, errSendTest
		},
		AfterRequest: func(*Transaction, *http.Response) error {
			afterRequest = true
			return nil
		},
		OnError: func(_ *Transaction, _ *http.Request, err error) error {
			onError = true
			return err
		},
	}

	later := Option{
		ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
			laterOption = true
			return nil, nil
		},
	}

	err := Post(ts.URL).AllowPrivateIPs(true).With(refuse, later).Send()

	require.ErrorIs(t, err, errSendTest)
	require.Zero(t, requests)
	require.False(t, afterRequest)
	require.False(t, onError)
	require.False(t, laterOption)
}

// closeRecorder is a response body that records whether it was closed
type closeRecorder struct {
	io.Reader
	closed bool
}

// Close records the call
func (recorder *closeRecorder) Close() error {
	recorder.closed = true
	return nil
}

// TestSend_ModifyRequestErrorWinsOverResponse verifies that a hook returning both an error and
// a response refuses the request, and that the unused response body is closed
func TestSend_ModifyRequestErrorWinsOverResponse(t *testing.T) {

	body := &closeRecorder{Reader: strings.NewReader(`{}`)}

	option := Option{
		ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: body}, errSendTest
		},
	}

	err := Get("http://127.0.0.1:0").AllowPrivateIPs(true).With(option).Send()

	require.ErrorIs(t, err, errSendTest)
	require.True(t, body.closed)
}

func TestSend_UnsupportedRequestContentType(t *testing.T) {

	ts := jsonServer(200, `{}`)
	defer ts.Close()

	// A POST with a content type that has no encoder fails when assembling the request body
	err := Post(ts.URL).AllowPrivateIPs(true).ContentType("application/octet-stream").Send()
	require.Error(t, err)
}

func TestSend_PostFormRoundTrip(t *testing.T) {

	var receivedContentType string
	var receivedBody string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedContentType = r.Header.Get(ContentType)
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		receivedBody = string(buf)
		w.WriteHeader(200)
	}))
	defer ts.Close()

	err := Post(ts.URL).AllowPrivateIPs(true).Form("a", "1").Form("b", "2").Send()
	require.NoError(t, err)
	require.Equal(t, ContentTypeForm, receivedContentType)
	require.Equal(t, "a=1&b=2", receivedBody)
}

var errSendTest = errTestRemote("synthetic option error")

type errTestRemote string

func (e errTestRemote) Error() string { return string(e) }

// TestSend_SuccessStatusRange verifies that every 2xx is a success, and that its neighbors are not
func TestSend_SuccessStatusRange(t *testing.T) {

	check := func(status int, isSuccess bool) {
		t.Helper()

		ts := jsonServer(status, `{}`)
		defer ts.Close()

		err := Get(ts.URL).AllowPrivateIPs(true).Send()
		require.Equal(t, isSuccess, err == nil, "status %d", status)
	}

	check(200, true)
	check(299, true)
	check(300, false)
}

// TestSend_FailureObjectKeepsStatus verifies that decoding an error document leaves the server's code in place
func TestSend_FailureObjectKeepsStatus(t *testing.T) {

	ts := jsonServer(404, `{"error":"not found"}`)
	defer ts.Close()

	failure := map[string]any{}
	err := Get(ts.URL).AllowPrivateIPs(true).Error(&failure).Send()

	require.Equal(t, http.StatusNotFound, derp.ErrorCode(err))
	require.Equal(t, "not found", failure["error"])
}

// TestSend_UnparseableFailureIsInternal verifies that an error document that does not decode is a 500
func TestSend_UnparseableFailureIsInternal(t *testing.T) {

	ts := jsonServer(400, "not json")
	defer ts.Close()

	failure := map[string]any{}
	err := Get(ts.URL).AllowPrivateIPs(true).Error(&failure).Send()

	require.Equal(t, http.StatusInternalServerError, derp.ErrorCode(err))
}

// TestSend_RedirectCap verifies exactly how many requests a redirect loop is allowed
func TestSend_RedirectCap(t *testing.T) {

	requests := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer ts.Close()

	require.Error(t, Get(ts.URL).AllowPrivateIPs(true).Send())
	require.Equal(t, maxRedirects, requests)
}

// TestSend_InvalidMethod verifies that a method that is not an HTTP token is refused
func TestSend_InvalidMethod(t *testing.T) {
	err := New().Method("BAD METHOD").URL("http://example.com").Send()
	require.Error(t, err)
	require.Equal(t, http.StatusInternalServerError, derp.ErrorCode(err))
}

// TestSend_NilBodies verifies that a response with no body is safe on each path that closes one
func TestSend_NilBodies(t *testing.T) {

	// A hook that refuses the request while also returning a response with no body
	refuse := Option{
		ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK}, errSendTest
		},
	}
	require.ErrorIs(t, Get("http://example.com").With(refuse).Send(), errSendTest)

	// A substituted response with no body, then a hook that fails
	replace := Option{
		ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK}, nil
		},
		AfterRequest: func(*Transaction, *http.Response) error {
			return errSendTest
		},
	}
	require.ErrorIs(t, Get("http://example.com").With(replace).Send(), errSendTest)
}

// TestSend_ModifyRequestResponseWithoutBody verifies that a substituted response with a nil Body reads as empty
func TestSend_ModifyRequestResponseWithoutBody(t *testing.T) {

	// substitute answers every request with the given status and no body
	substitute := func(status int) Option {
		return Option{
			ModifyRequest: func(*Transaction, *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: status}, nil
			},
		}
	}

	// A success leaves an empty result
	result := "unchanged"
	tx := Get("http://example.com").With(substitute(http.StatusNoContent)).Result(&result)
	require.NoError(t, tx.Send())
	require.Equal(t, "", result)

	body, err := tx.ResponseBody()
	require.NoError(t, err)
	require.Empty(t, body)

	// A failure still reports its own status
	err = Get("http://example.com").With(substitute(http.StatusNotFound)).Send()
	require.Equal(t, http.StatusNotFound, derp.ErrorCode(err))
}

// TestSend_BodyErrorOmitsBody verifies that a body that cannot be encoded is reported without its contents
func TestSend_BodyErrorOmitsBody(t *testing.T) {

	const secret = "SECRETTOKEN"

	// NaN has no JSON form, and a map has no XML form, so every encoder refuses this body
	body := map[string]any{"password": secret, "score": math.NaN()}

	// requireNoDetail reads each detail in the chain, because derp's JSON form hides one that JSON
	// cannot encode, and derp-mongo stores it anyway
	requireNoDetail := func(t *testing.T, err error) {
		t.Helper()
		requireNoSecret(t, err, secret)

		for ; err != nil; err = errors.Unwrap(err) {
			require.NotContains(t, fmt.Sprintf("%+v", derp.Details(err)), secret)
		}
	}

	check := func(name string, tx *Transaction) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			_, err := tx.RequestBody()
			requireNoDetail(t, err)
			requireNoDetail(t, tx.Send())
		})
	}

	check("json", Post("http://example.com").JSON(body))
	check("xml", Post("http://example.com").XML(body))
	check("unsupported type", Post("http://example.com").ContentType("application/octet-stream").JSON(body))
}
