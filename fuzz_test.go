package remote

import (
	"encoding/json"
	"net/url"
	"testing"
)

// FuzzTransactionUnmarshalJSON confirms that decoding arbitrary bytes into a
// Transaction never panics. Malformed input should return an error, not crash.
func FuzzTransactionUnmarshalJSON(f *testing.F) {

	f.Add([]byte(`{"method":"GET","url":"http://x.com"}`))
	f.Add([]byte(`{"header":{"Accept":"text/plain"}}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`not json`))
	f.Add([]byte(`{"query":"a=1&b=2"}`))

	f.Fuzz(func(_ *testing.T, data []byte) {
		tx := New()
		_ = json.Unmarshal(data, tx)
	})
}

// FuzzAssembleBearCap confirms the BearCap URL parser never panics on arbitrary
// URL strings.
func FuzzAssembleBearCap(f *testing.F) {

	f.Add("bear:?t=token&u=http://target.com")
	f.Add("bear:?u=http://target.com")
	f.Add("bear:?t=token")
	f.Add("http://normal.com")
	f.Add("bear:?%zz")

	f.Fuzz(func(_ *testing.T, url string) {
		tx := Get(url)
		_ = tx.assembleBearCap()
	})
}

// FuzzRequestURL confirms that Query keeps the URL's own query and fragment, and always adds its value
func FuzzRequestURL(f *testing.F) {

	f.Add("http://example.com/items?foo=1", "bar", "2")
	f.Add("http://example.com/items#section", "bar", "2")
	f.Add("http://example.com/items?", "", "a&b=c#d")
	f.Add("http://example.com/%zz", "bar", "2")

	f.Fuzz(func(t *testing.T, base string, name string, value string) {

		before, err := url.Parse(base)

		if err != nil {
			return
		}

		result := Get(base).Query(name, value).RequestURL()
		after, err := url.Parse(result)

		if err != nil {
			t.Fatalf("%q became unparseable: %q", base, result)
		}

		if (after.Host != before.Host) || (after.Fragment != before.Fragment) {
			t.Fatalf("%q changed host or fragment: %q", base, result)
		}

		want := url.Values{name: {value}}.Encode()

		if before.RawQuery != "" {
			want = before.RawQuery + "&" + want
		}

		if after.RawQuery != want {
			t.Fatalf("%q: query is %q, want %q", base, after.RawQuery, want)
		}
	})
}
