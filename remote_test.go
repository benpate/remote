package remote

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/benpate/derp"
	"github.com/stretchr/testify/require"
)

func TestRequestMethods(t *testing.T) {

	getTxn := Get("someurl.com")
	require.Equal(t, "GET", getTxn.method)
	require.Equal(t, "someurl.com", getTxn.url)

	postTxn := Post("someurl.com")
	require.Equal(t, "POST", postTxn.method)
	require.Equal(t, "someurl.com", postTxn.url)

	putTxn := Put("someurl.com")
	require.Equal(t, "PUT", putTxn.method)
	require.Equal(t, "someurl.com", putTxn.url)

	patchTxn := Patch("someurl.com")
	require.Equal(t, "PATCH", patchTxn.method)
	require.Equal(t, "someurl.com", patchTxn.url)

	deleteTxn := Delete("someurl.com")
	require.Equal(t, "DELETE", deleteTxn.method)
	require.Equal(t, "someurl.com", deleteTxn.url)
}

// TestGet verifies that Get decodes a JSON list into a slice of structs
func TestGet(t *testing.T) {

	server := jsonServer(http.StatusOK, `[{"id":1,"name":"Leanne Graham","username":"Bret","email":"Sincere@april.biz"}]`)
	t.Cleanup(server.Close)

	users := []struct {
		ID       int
		Name     string
		Username string
		Email    string
	}{}

	require.NoError(t, Get(server.URL).AllowPrivateIPs(true).Result(&users).Send())

	require.Len(t, users, 1)
	require.Equal(t, 1, users[0].ID)
	require.Equal(t, "Leanne Graham", users[0].Name)
	require.Equal(t, "Bret", users[0].Username)
	require.Equal(t, "Sincere@april.biz", users[0].Email)
}

func TestPost(t *testing.T) {

	ts := echoBodyServer()
	defer ts.Close()

	body := map[string]string{
		"first":  "1",
		"second": "2",
		"third":  "3",
	}

	success := map[string]any{}
	failure := map[string]any{}

	txn := Post(ts.URL).
		AllowPrivateIPs(true).
		JSON(body).
		Result(&success).
		Error(&failure)

	if err := txn.Send(); err != nil {
		derp.Report(err)
		t.Fail()
	}

	require.Equal(t, "1", success["first"])
	require.Equal(t, "2", success["second"])
	require.Equal(t, "3", success["third"])
}

func echoBodyServer() *httptest.Server {

	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		w.Header().Set("Content-Type", r.Header.Get("Content-Type"))

		body := new(bytes.Buffer)
		_, _ = body.ReadFrom(r.Body)
		_, _ = w.Write(body.Bytes())
	}))
}
