package remote

import (
	"encoding/json"
	"maps"
	"net/http"

	"github.com/benpate/derp"
	"github.com/benpate/rosetta/convert"
)

// MarshalJSON implements the json.Marshaler interface,
// which writes the Transaction object to a JSON string.
func (t *Transaction) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.MarshalMap())
}

// UnmarshalJSON implements the json.Unmarshaler interface,
// which reads a Transaction object from a JSON string.
func (t *Transaction) UnmarshalJSON(data []byte) error {

	const location = "remote.Transaction.UnmarshalJSON"

	value := make(map[string]any)

	// RULE: Neither error carries the input, because its headers can contain a credential
	if err := json.Unmarshal(data, &value); err != nil {
		return derp.Wrap(err, location, "Error unmarshalling JSON")
	}

	if err := t.UnmarshalMap(value); err != nil {
		return derp.Wrap(err, location, "Error unmarshalling map")
	}

	// Reconstituted, just add water
	return nil
}

// MarshalMap converts a Transaction object into a map[string]any
func (t *Transaction) MarshalMap() map[string]any {

	const location = "remote.Transaction.MarshalMap"

	var body []byte

	if t.method != http.MethodGet {

		var err error
		body, err = t.RequestBody()

		if err != nil {
			derp.Report(derp.Wrap(err, location, "Error reading request body"))
		}
	}

	result := map[string]any{
		"method": t.method,
		"url":    t.url,
		"header": t.header,
		"query":  t.query,
		"form":   t.form,
		"date":   t.header["Date"],
		"body":   string(body),
	}

	return result
}

// UnmarshalMap populates a Transaction object from a map[string]any
func (t *Transaction) UnmarshalMap(value map[string]any) error {

	t.method = convert.String(value["method"])
	t.url = convert.String(value["url"])
	t.body = convert.String(value["body"])

	// RULE: Copy each map, because convert returns the caller's own map when the type already matches
	t.query = convert.URLValues(value["query"]).Clone()
	t.form = convert.URLValues(value["form"]).Clone()
	t.header = make(map[string]string)
	maps.Copy(t.header, convert.MapOfString(value["header"]))

	// An empty value would be sent as a blank "Date" header, so only a real date is restored
	if date := convert.String(value["date"]); date != "" {
		t.header["Date"] = date
	}

	return nil
}
