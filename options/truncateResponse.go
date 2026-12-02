package options

import (
	"io"
	"net/http"

	"github.com/benpate/remote"
)

// TruncateResponse is a remote.Option that reads no more than maxBytes of a response body and
// drops the rest without an error. A limit of zero or less keeps nothing.
func TruncateResponse(maxBytes int64) remote.Option {

	return remote.Option{

		// This is executed on every Response before its body is read
		AfterRequest: func(_ *remote.Transaction, response *http.Response) error {

			// A response with no body has nothing to truncate
			if response.Body == nil {
				return nil
			}

			// RULE: Close still reaches the real body, which releases the connection
			response.Body = struct {
				io.Reader
				io.Closer
			}{
				Reader: io.LimitReader(response.Body, maxBytes),
				Closer: response.Body,
			}

			// That is quite enough out of you
			return nil
		},
	}
}
