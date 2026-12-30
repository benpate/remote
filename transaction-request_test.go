package remote

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRequestURL_NoQuery(t *testing.T) {
	tx := Get("http://example.com/path")
	require.Equal(t, "http://example.com/path", tx.RequestURL())
}

func TestRequestURL_WithQuery(t *testing.T) {
	tx := Get("http://example.com/path").Query("a", "1").Query("b", "2")
	require.Equal(t, "http://example.com/path?a=1&b=2", tx.RequestURL())
}

func TestRequestURL_AppendsToExistingQuery(t *testing.T) {
	tx := Get("http://example.com/path?existing=1").Query("a", "2").Query("b", "3")
	require.Equal(t, "http://example.com/path?existing=1&a=2&b=3", tx.RequestURL())
}

func TestRequestURL_PreservesFragment(t *testing.T) {
	tx := Get("http://example.com/path#section").Query("a", "1")
	require.Equal(t, "http://example.com/path?a=1#section", tx.RequestURL())

	txWithQuery := Get("http://example.com/path?existing=1#section").Query("a", "2")
	require.Equal(t, "http://example.com/path?existing=1&a=2#section", txWithQuery.RequestURL())
}

func TestRequestURL_EmptyExistingQuery(t *testing.T) {
	tx := Get("http://example.com/path?").Query("a", "1")
	require.Equal(t, "http://example.com/path?a=1", tx.RequestURL())
}

func TestRequestURL_LiveSendWithExistingQuery(t *testing.T) {
	var gotFoo, gotBar string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFoo = r.URL.Query().Get("foo")
		gotBar = r.URL.Query().Get("bar")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	err := Get(server.URL + "/items?foo=1").Query("bar", "2").AllowPrivateIPs(true).Send()
	require.NoError(t, err)
	require.Equal(t, "1", gotFoo)
	require.Equal(t, "2", gotBar)
}

func TestRequestBody_String(t *testing.T) {
	tx := Post("http://example.com").Body("hello world")
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("hello world"), body)
}

func TestRequestBody_Bytes(t *testing.T) {
	tx := New()
	tx.body = []byte("raw bytes")
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("raw bytes"), body)
}

func TestRequestBody_Reader(t *testing.T) {
	tx := New()
	tx.body = strings.NewReader("from reader")
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("from reader"), body)
}

func TestRequestBody_ReaderIsRepeatable(t *testing.T) {

	// Reading a stream consumes it, so RequestBody keeps the bytes. A second call
	// (MarshalMap logging the transaction, or a retried Send) must see the same
	// body, not an empty one.
	tx := New()
	tx.body = strings.NewReader("from reader")

	first, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("from reader"), first)

	second, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("from reader"), second)
}

func TestRequestBody_ReaderResultIsACopy(t *testing.T) {

	// The bytes handed back are a copy, so a caller mutating them cannot alter
	// the body that the transaction will actually send.
	tx := New()
	tx.body = strings.NewReader("from reader")

	first, err := tx.RequestBody()
	require.NoError(t, err)
	first[0] = 'X'

	second, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte("from reader"), second)
}

func TestRequestBody_EmptyPlain(t *testing.T) {
	// With no content type, the body is empty
	tx := New()
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, []byte{}, body)
}

func TestRequestBody_Form(t *testing.T) {
	tx := Post("http://example.com").Form("a", "1").Form("b", "2")
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.Equal(t, "a=1&b=2", string(body))
}

func TestRequestBody_JSON(t *testing.T) {
	tx := Post("http://example.com").JSON(map[string]int{"x": 1})
	body, err := tx.RequestBody()
	require.NoError(t, err)
	require.JSONEq(t, `{"x":1}`, string(body))
}

func TestRequestBody_JSONError(t *testing.T) {
	// A value that cannot be marshalled to JSON returns an error
	tx := Post("http://example.com").JSON(make(chan int))
	_, err := tx.RequestBody()
	require.Error(t, err)
}

func TestRequestBody_UnsupportedContentType(t *testing.T) {
	// XML content type is not handled by RequestBody's marshaller switch
	tx := Post("http://example.com").ContentType(ContentTypeXML)
	_, err := tx.RequestBody()
	require.Error(t, err)
}

func TestIsContentTypeEmpty(t *testing.T) {
	tx := New()
	require.True(t, tx.isContentTypeEmpty())

	tx.ContentType("application/json")
	require.False(t, tx.isContentTypeEmpty())
}

func TestBody_DoesNotOverrideContentType(t *testing.T) {
	// If a content type is already set, Body() should not override it
	tx := Post("http://example.com").ContentType(ContentTypeJSON).Body("text")
	require.Equal(t, ContentTypeJSON, tx.header[ContentType])
}
