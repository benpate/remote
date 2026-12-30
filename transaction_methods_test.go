package remote

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMethodAndURL(t *testing.T) {

	tx := New().Method("CUSTOM").URL("http://example.com/path")

	require.Equal(t, "CUSTOM", tx.method)
	require.Equal(t, "http://example.com/path", tx.url)
}

func TestWithRoundTripper(t *testing.T) {

	wrap := func(next http.RoundTripper) http.RoundTripper { return next }
	tx := New().WithRoundTripper(wrap)

	require.NotNil(t, tx.roundTripper)
}

func TestUserAgent(t *testing.T) {

	tx := Get("http://example.com").UserAgent("MyAgent/1.0")
	require.Equal(t, "MyAgent/1.0", tx.header[UserAgent])
}

func TestResultAndError(t *testing.T) {

	success := map[string]any{}
	failure := map[string]any{}

	tx := Get("http://example.com").Result(&success).Error(&failure)

	require.Equal(t, &success, tx.success)
	require.Equal(t, &failure, tx.failure)
}

func TestWith(t *testing.T) {

	option1 := Option{}
	option2 := Option{}

	tx := Get("http://example.com").With(option1).With(option2)
	require.Equal(t, 2, len(tx.options))
}

func TestChaining_ReturnsSameTransaction(t *testing.T) {

	// Every chaining method should return the same underlying transaction
	tx := New()
	require.Same(t, tx, tx.Method("GET"))
	require.Same(t, tx, tx.URL("http://x.com"))
	require.Same(t, tx, tx.Get("http://x.com"))
	require.Same(t, tx, tx.Post("http://x.com"))
	require.Same(t, tx, tx.Put("http://x.com"))
	require.Same(t, tx, tx.Patch("http://x.com"))
	require.Same(t, tx, tx.Delete("http://x.com"))
	require.Same(t, tx, tx.Header("a", "b"))
	require.Same(t, tx, tx.ContentType("text/plain"))
	require.Same(t, tx, tx.Query("a", "b"))
	require.Same(t, tx, tx.Form("a", "b"))
	require.Same(t, tx, tx.Body("x"))
	require.Same(t, tx, tx.Result(nil))
	require.Same(t, tx, tx.Error(nil))
}

func TestNew_Defaults(t *testing.T) {

	tx := New()

	require.NotNil(t, tx.header)
	require.NotNil(t, tx.query)
	require.NotNil(t, tx.form)
	require.NotNil(t, tx.options)
	require.Equal(t, "", tx.method)
	require.Equal(t, "", tx.url)
}

func TestOptions_Function(t *testing.T) {

	// Options filters a list of `any` values, keeping only remote.Option values
	opt1 := Option{}
	opt2 := Option{}

	result := Options(opt1, "not an option", 42, opt2)
	require.Equal(t, 2, len(result))
}

func TestOptions_Empty(t *testing.T) {
	result := Options()
	require.NotNil(t, result)
	require.Equal(t, 0, len(result))
}

// TestTransaction_ZeroValue verifies that a Transaction that did not come from New can be built and sent
func TestTransaction_ZeroValue(t *testing.T) {

	var header http.Header
	var query, body string

	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, request *http.Request) {
		header = request.Header
		query = request.URL.RawQuery
		content, _ := io.ReadAll(request.Body) // a failed read leaves a body that fails the test below
		body = string(content)
	}))
	t.Cleanup(server.Close)

	var tx Transaction

	err := tx.Post(server.URL).
		AllowPrivateIPs(true).
		Header("X-Custom", "one").
		Query("a", "1").
		Query("a", "2").
		Form("b", "3").
		Form("b", "4").
		Send()

	require.NoError(t, err)
	require.Equal(t, "one", header.Get("X-Custom"))
	require.Equal(t, ContentTypeForm, header.Get(ContentType))
	require.Equal(t, "a=1&a=2", query)
	require.Equal(t, "b=3&b=4", body)
}

// TestTransaction_ZeroValueSetters verifies that each setter works as the first call on a zero value
func TestTransaction_ZeroValueSetters(t *testing.T) {

	check := func(name string, set func(*Transaction) *Transaction, contentType string) {
		t.Helper()

		tx := set(&Transaction{})
		require.Equal(t, contentType, tx.header[ContentType], name)
	}

	check("Header", func(tx *Transaction) *Transaction { return tx.Header("X-Custom", "one") }, "")
	check("Accept", func(tx *Transaction) *Transaction { return tx.Accept(ContentTypeJSON) }, "")
	check("Query", func(tx *Transaction) *Transaction { return tx.Query("a", "1") }, "")
	check("Form", func(tx *Transaction) *Transaction { return tx.Form("a", "1") }, ContentTypeForm)
	check("Body", func(tx *Transaction) *Transaction { return tx.Body("one") }, ContentTypePlain)
	check("JSON", func(tx *Transaction) *Transaction { return tx.JSON("one") }, ContentTypeJSON)
	check("XML", func(tx *Transaction) *Transaction { return tx.XML("one") }, ContentTypeXML)
}
