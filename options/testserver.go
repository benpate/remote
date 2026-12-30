package options

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/benpate/derp"
	"github.com/benpate/remote"
)

// TestServer is a remote.Option that mocks requests for a specific hostname.
func TestServer(hostname string, filesystem fs.FS) remote.Option {

	const location = "remote.options.TestServer"

	// errorResponse just simplifies error handling in the actual option.
	errorResponse := func(request *http.Request, err error) *http.Response {

		derp.Report(err)
		body := io.NopCloser(strings.NewReader(err.Error()))

		return &http.Response{
			Request:    request,
			StatusCode: http.StatusNotFound,
			Body:       body,
		}
	}

	// Generate the actual option
	return remote.Option{

		ModifyRequest: func(_ *remote.Transaction, request *http.Request) (*http.Response, error) {

			// Only match requests for the specified hostname
			if request.URL.Hostname() != hostname {
				return nil, nil
			}

			// RULE: Opening a file on a nil filesystem panics
			if filesystem == nil {
				return nil, derp.Internal(location, "Filesystem must not be nil")
			}

			// Locate the file using the URL path
			filename := strings.TrimPrefix(request.URL.Path, "/")
			file, err := filesystem.Open(filename)

			if err != nil {
				return errorResponse(request, err), nil
			}

			// Read the response from the fs.File
			response, err := http.ReadResponse(bufio.NewReader(file), request)

			if err != nil {
				_ = file.Close()
				return errorResponse(request, err), nil
			}

			// Tie the file's lifetime to the response body so it is closed when
			// the caller closes the body.
			response.Body = fileBackedBody{ReadCloser: response.Body, file: file}

			// I see this as a complete success!
			return response, nil
		},
	}
}

// fileBackedBody closes the backing file when the response body is closed, so a
// file opened to serve a mocked response is not leaked.
type fileBackedBody struct {
	io.ReadCloser
	file fs.File
}

// Close closes both the response body and the file backing it.
func (b fileBackedBody) Close() error {
	return errors.Join(b.ReadCloser.Close(), b.file.Close())
}
