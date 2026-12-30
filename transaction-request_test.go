package remote

import (
	"bytes"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/benpate/derp"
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

	err := Get(server.URL+"/items?foo=1").Query("bar", "2").AllowPrivateIPs(true).Send()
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
	// This content type is not handled by RequestBody's marshaller switch
	tx := Post("http://example.com").ContentType("application/octet-stream")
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

// TestRequestURL_RepeatedName verifies that Query adds to a name already in the URL, and does not replace it
func TestRequestURL_RepeatedName(t *testing.T) {
	tx := Get("http://example.com/path?a=1").Query("a", "2")
	require.Equal(t, "http://example.com/path?a=1&a=2", tx.RequestURL())
}

// TestRequestURL_KeepsExistingQueryVerbatim verifies that the URL's own query is not reordered or re-encoded
func TestRequestURL_KeepsExistingQueryVerbatim(t *testing.T) {
	tx := Get("http://example.com/path?z=1&b=x%20y&sig=a+b").Query("a", "2")
	require.Equal(t, "http://example.com/path?z=1&b=x%20y&sig=a+b&a=2", tx.RequestURL())
}

// TestRequestURL_Unparseable verifies that a URL that does not parse is still returned with its query
func TestRequestURL_Unparseable(t *testing.T) {
	tx := Get("http://example.com/%zz").Query("a", "1")
	require.Equal(t, "http://example.com/%zz?a=1", tx.RequestURL())
}

// TestRequestBody_ReaderError verifies that a reader that fails is reported, with its cause
func TestRequestBody_ReaderError(t *testing.T) {
	failure := errors.New("reader failed")

	tx := New()
	tx.body = iotest.ErrReader(failure)

	_, err := tx.RequestBody()
	require.ErrorIs(t, err, failure)
}

// TestRequestBody_XML verifies that a value is encoded under each XML content type, and decodes back unchanged
func TestRequestBody_XML(t *testing.T) {

	type person struct {
		XMLName xml.Name `xml:"person"`
		Name    string   `xml:"name"`
	}

	// XML sets the standard content type when there is none
	tx := Post("http://example.com").XML(person{Name: "Sarah & <Co>"})
	require.Equal(t, ContentTypeXML, tx.header[ContentType])

	for _, contentType := range []string{ContentTypeXML, "text/xml", ContentTypeRSSXML, ContentTypeAtomXML} {

		body, err := tx.ContentType(contentType).RequestBody()
		require.NoError(t, err, contentType)
		require.Equal(t, "<person><name>Sarah &amp; &lt;Co&gt;</name></person>", string(body), contentType)

		var decoded person
		require.NoError(t, xml.Unmarshal(body, &decoded), contentType)
		require.Equal(t, "Sarah & <Co>", decoded.Name, contentType)
	}
}

// TestRequestBody_XMLString verifies that text that is already encoded is sent as it is
func TestRequestBody_XMLString(t *testing.T) {
	body, err := Post("http://example.com").XML("<a>1</a>").RequestBody()
	require.NoError(t, err)
	require.Equal(t, "<a>1</a>", string(body))
}

// TestRequestBody_XMLError verifies that a value with no XML form is an error, and not a panic
func TestRequestBody_XMLError(t *testing.T) {
	for _, value := range []any{make(chan int), map[string]string{"a": "1"}, func() {}} {
		_, err := Post("http://example.com").XML(value).RequestBody()
		require.Error(t, err, "%T", value)
	}
}

// TestRequestBody_XMLNil verifies that an XML request with no value has an empty body
func TestRequestBody_XMLNil(t *testing.T) {
	body, err := Post("http://example.com").XML(nil).RequestBody()
	require.NoError(t, err)
	require.Empty(t, body)
}

// TestRequestBody_NilReader verifies that a nil pointer passed as a reader returns an error
func TestRequestBody_NilReader(t *testing.T) {

	check := func(name string, tx *Transaction) {
		t.Helper()

		result, err := tx.RequestBody()
		require.True(t, derp.IsInternal(err), name)
		require.ErrorContains(t, err, "nil io.Reader", name)
		require.Nil(t, result, name)
	}

	check("JSON", Post("https://example.com").JSON((*bytes.Buffer)(nil)))
	check("XML", Post("https://example.com").XML((*strings.Reader)(nil)))
}
