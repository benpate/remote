package remote

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"net/url"

	"github.com/benpate/derp"
)

// RequestURL returns the full URL for this request, including query string parameters.
func (t *Transaction) RequestURL() string {
	if len(t.query) == 0 {
		return t.url
	}

	encoded := t.query.Encode()

	parsed, err := url.Parse(t.url)

	if err != nil {
		return t.url + "?" + encoded
	}

	// Preserve existing query parameters and any fragment instead of blindly
	// appending a second "?" or placing query parameters inside the fragment.
	if parsed.RawQuery != "" {
		parsed.RawQuery += "&" + encoded
	} else {
		parsed.RawQuery = encoded
	}

	return parsed.String()
}

// RequestBody returns the serialized body of the request as a slice of bytes.
func (t *Transaction) RequestBody() ([]byte, error) {

	const location = "remote.Transaction.RequestBody"

	// If we already have a reader for the Body, then just return that.
	switch typedValue := t.body.(type) {

	case io.Reader:

		// RULE: Reading from a nil pointer panics
		if isNil(typedValue) {
			return nil, derp.Internal(location, "Request body must not be a nil io.Reader")
		}

		result, err := io.ReadAll(typedValue)

		if err != nil {
			return nil, derp.Wrap(err, location, "Reading request body from io.Reader")
		}

		// Reading a stream consumes it, so keep the bytes as the new body. Without
		// this, a second call -- MarshalMap logging the transaction, or a retried
		// Send -- would drain the reader and quietly send an empty request.
		t.body = result

		// Return a copy, for the same reason as the []byte case below.
		return bytes.Clone(result), nil

	case string:
		return []byte(typedValue), nil

	case []byte:
		// Return a copy so a caller mutating the result cannot alter the
		// transaction's body through its shared backing array.
		return bytes.Clone(typedValue), nil
	}

	contentType := t.header[ContentType]

	// Otherwise, use the correct Marshaller, based on the ContentType of the request
	switch contentType {

	case "", ContentTypePlain:
		return []byte{}, nil

	case ContentTypeForm:
		return []byte(t.form.Encode()), nil

	case ContentTypeJSON,
		ContentTypeJSONLD,
		ContentTypeActivityPub,
		ContentTypeJSONResourceDescriptor,
		ContentTypeJSONFeed,
		contentTypeNonStandardJSONText:

		result, err := json.Marshal(t.body)

		if err != nil {
			err = derp.WrapHTTPError(err, t.request, t.response)
			err = derp.Wrap(err, location, "Error Marshalling JSON", derp.WithInternal())
			return nil, err
		}

		return result, nil

	case ContentTypeXML,
		contentTypeNonStandardXMLText,
		ContentTypeRSSXML,
		ContentTypeAtomXML:

		// RULE: encoding/xml overflows the stack on a value that refers to itself, and that
		// cannot be recovered. encoding/json detects the same value and returns an error.
		if isTooDeepForXML(t.body) {
			return nil, derp.Internal(location, "Request body refers to itself, or is nested too deeply to encode as XML")
		}

		result, err := xml.Marshal(t.body)

		if err != nil {
			return nil, derp.Wrap(err, location, "Error Marshalling XML", derp.WithInternal())
		}

		return result, nil
	}

	// Fall through to here means that we have an unrecognized content type.  Return an error.
	var err error
	err = derp.NewHTTPError(t.request, t.response)
	err = derp.Wrap(err, location, "Unsupported Content-Type", contentType, derp.WithInternal())
	return []byte{}, err
}
