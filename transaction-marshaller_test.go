package remote

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMarshalMap_Get(t *testing.T) {

	tx := Get("http://example.com").Query("a", "1").Header("X-Custom", "value")

	result := tx.MarshalMap()

	require.Equal(t, "GET", result["method"])
	require.Equal(t, "http://example.com", result["url"])
	require.Equal(t, "", result["body"]) // GET requests carry no body
}

func TestMarshalMap_PostBody(t *testing.T) {

	tx := Post("http://example.com").Body("payload")

	result := tx.MarshalMap()
	require.Equal(t, "POST", result["method"])
	require.Equal(t, "payload", result["body"])
}

func TestMarshalJSON_RoundTrip(t *testing.T) {

	tx := Post("http://example.com").Body("hello").Header("X-Test", "1")

	data, err := json.Marshal(tx)
	require.NoError(t, err)

	restored := New()
	require.NoError(t, json.Unmarshal(data, restored))

	require.Equal(t, "POST", restored.method)
	require.Equal(t, "http://example.com", restored.url)
	require.Equal(t, "hello", restored.body)
	require.Equal(t, "1", restored.header["X-Test"])
}

func TestMarshalJSON_RoundTripForm(t *testing.T) {

	tx := Post("http://example.com").Form("name", "Sarah").Form("age", "42")

	data, err := json.Marshal(tx)
	require.NoError(t, err)

	restored := New()
	require.NoError(t, json.Unmarshal(data, restored))

	// Form data must survive the round-trip; MarshalMap emits "form" and
	// UnmarshalMap reads it.
	require.Equal(t, "Sarah", restored.form.Get("name"))
	require.Equal(t, "42", restored.form.Get("age"))
}

func TestUnmarshalJSON_Error(t *testing.T) {
	tx := New()
	require.Error(t, json.Unmarshal([]byte("not json"), tx))
}

func TestUnmarshalMap_Full(t *testing.T) {

	tx := New()
	err := tx.UnmarshalMap(map[string]any{
		"method": "PUT",
		"url":    "http://target.com",
		"body":   "the body",
		"header": map[string]string{"Accept": "text/plain"},
		"date":   "2026-01-02",
	})

	require.NoError(t, err)
	require.Equal(t, "PUT", tx.method)
	require.Equal(t, "http://target.com", tx.url)
	require.Equal(t, "the body", tx.body)
	require.Equal(t, "text/plain", tx.header["Accept"])
	require.Equal(t, "2026-01-02", tx.header["Date"])
}

// TestUnmarshalJSON_WrongShape verifies that valid JSON that is not an object is refused.
// json.Unmarshal rejects malformed JSON itself, so only this input reaches UnmarshalJSON.
func TestUnmarshalJSON_WrongShape(t *testing.T) {
	require.Error(t, json.Unmarshal([]byte(`[1,2,3]`), New()))
}

// TestMarshalMap_BodyError verifies that a body that cannot be encoded is written as an empty string
func TestMarshalMap_BodyError(t *testing.T) {
	result := Post("http://example.com").JSON(make(chan int)).MarshalMap()
	require.Equal(t, "POST", result["method"])
	require.Equal(t, "", result["body"])
}

// TestUnmarshalJSON_ErrorOmitsInput verifies that malformed input is reported without its credentials
func TestUnmarshalJSON_ErrorOmitsInput(t *testing.T) {

	const secret = "SECRETTOKEN"
	input := []byte(`{"header":{"Authorization":"Bearer ` + secret + `"`)

	// Called directly, because json.Unmarshal rejects malformed JSON before it reaches this method
	err := New().UnmarshalJSON(input)
	requireNoSecret(t, err, secret)

	// A []byte detail is written as base64, which would hide the secret from the check above
	require.NotContains(t, errorJSON(t, err), base64.StdEncoding.EncodeToString(input))
}

// TestUnmarshalMap_LeavesTheSourceAlone verifies that a restored transaction shares no map with its source
func TestUnmarshalMap_LeavesTheSourceAlone(t *testing.T) {

	source := Get("http://example.com").Accept("text/plain").Query("q", "1").Form("f", "1")

	restored := New()
	require.NoError(t, restored.UnmarshalMap(source.MarshalMap()))
	restored.Header("X-New", "1").Query("q", "2").Form("f", "2")

	require.Equal(t, map[string]string{Accept: "text/plain", ContentType: ContentTypeForm}, source.header)
	require.Equal(t, url.Values{"q": {"1"}}, source.query)
	require.Equal(t, url.Values{"f": {"1"}}, source.form)
}

// TestUnmarshalMap_Date verifies that a date is restored from either place, and never as an empty header
func TestUnmarshalMap_Date(t *testing.T) {

	// No date anywhere adds no header
	restored := New()
	require.NoError(t, restored.UnmarshalMap(Get("http://example.com").MarshalMap()))
	require.NotContains(t, restored.header, "Date")

	// A date in the headers alone survives
	restored = New()
	require.NoError(t, restored.UnmarshalMap(map[string]any{"header": map[string]string{"Date": "2026-01-02"}}))
	require.Equal(t, "2026-01-02", restored.header["Date"])
}

// TestUnmarshalMap_Empty verifies that a transaction restored from nothing can still be filled in
func TestUnmarshalMap_Empty(t *testing.T) {

	for _, value := range []map[string]any{nil, {}, {"header": nil, "query": nil, "form": nil}} {
		tx := New()
		require.NoError(t, tx.UnmarshalMap(value))

		tx.Header("X-Test", "1").Query("q", "1").Form("f", "1")
		require.Equal(t, "1", tx.header["X-Test"])
		require.Equal(t, "1", tx.query.Get("q"))
		require.Equal(t, "1", tx.form.Get("f"))
	}
}
