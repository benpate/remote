package remote

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/benpate/derp"
	"github.com/benpate/redact"
	"github.com/benpate/uri"
)

// Transaction represents a single HTTP request/response to a remote HTTP server.
type Transaction struct {
	method          string            // HTTP method to use when sending the request
	url             string            // URL of the remote server to call
	header          map[string]string // HTTP Header values to send in the request
	query           url.Values        // Query String to append to the URL
	form            url.Values        // (if set) Form data to pass to the remote server as x-www-form-urlencoded
	body            any               // Other data to send in the body.  Encoding determined by header["Content-Type"]
	success         any               // Object to parse the response into -- IF the status code is successful
	failure         any               // Object to parse the response into -- IF the status code is NOT successful
	options         []Option          // options to execute on the request/response
	allowedHosts    []string          // (if set) request URL host must match one of these values
	allowPrivateIPs bool              // if FALSE (the default), refuse to connect to non-public (private/internal) IP addresses
	maxResponseSize int64             // maximum number of bytes to read from the response body
	ctx             context.Context   // NOSONAR(S8242): request-scoped builder

	request  *http.Request  // HTTP request that is delivered to the remote server
	response *http.Response // HTTP response that is returned from the remote server

	roundTripper func(http.RoundTripper) http.RoundTripper // (if set) wraps the base transport with caller-supplied middleware
}

/******************************************
 * Chaining API methods
 ******************************************/

// Method assigns the HTTP method for this transaction.
func (t *Transaction) Method(method string) *Transaction {
	t.method = method
	return t
}

// URL assigns the URL for this transaction.
func (t *Transaction) URL(url string) *Transaction {
	t.url = url
	return t
}

// Get assigns the HTTP method and URL for this transaction.
func (t *Transaction) Get(url string) *Transaction {
	t.method = http.MethodGet
	t.url = url
	return t
}

// Post assigns the HTTP method and URL for this transaction.
func (t *Transaction) Post(url string) *Transaction {
	t.method = http.MethodPost
	t.url = url
	return t
}

// Put assigns the HTTP method and URL for this transaction.
func (t *Transaction) Put(url string) *Transaction {
	t.method = http.MethodPut
	t.url = url
	return t
}

// Patch assigns the HTTP method and URL for this transaction.
func (t *Transaction) Patch(url string) *Transaction {
	t.method = http.MethodPatch
	t.url = url
	return t
}

// Delete assigns the HTTP method and URL for this transaction.
func (t *Transaction) Delete(url string) *Transaction {
	t.method = http.MethodDelete
	t.url = url
	return t
}

// WithRoundTripper wraps the transaction's SSRF-hardened base transport with the
// given middleware, letting callers add behavior such as caching or custom
// headers while keeping the private-IP guard underneath. The middleware receives
// the base transport as "next" and must delegate to it to perform the request.
func (t *Transaction) WithRoundTripper(wrap func(next http.RoundTripper) http.RoundTripper) *Transaction {
	t.roundTripper = wrap
	return t
}

// Header sets a designated header value in the HTTP request.
func (t *Transaction) Header(name string, value string) *Transaction {

	// RULE: Writing to a nil map panics, and a Transaction that did not come from New has no map
	if t.header == nil {
		t.header = make(map[string]string)
	}

	t.header[name] = value
	return t
}

// Accept sets the Accept header of the HTTP request, listing the content types in order of preference.
func (t *Transaction) Accept(contentTypes ...string) *Transaction {

	switch len(contentTypes) {
	case 0:
		return t.Header(Accept, "*/*")

	case 1:
		return t.Header(Accept, contentTypes[0])

	}

	// Build the Accept header, assigning each type a descending q-value. The
	// value is computed from the index (not by repeated subtraction, which drifts)
	// and floored at 0.1, since RFC 9110 requires q to stay within [0, 1] and a
	// q of 0 means "not acceptable".
	var accept strings.Builder

	for index, contentType := range contentTypes {

		q := 1.0 - (float64(index) * 0.1)
		if q < 0.1 {
			q = 0.1
		}

		if index > 0 {
			accept.WriteString(", ")
		}

		accept.WriteString(contentType)
		accept.WriteString(";q=")
		accept.WriteString(strconv.FormatFloat(q, 'f', 1, 64))
	}

	return t.Header(Accept, accept.String())
}

// ContentType sets the Content-Type header of the HTTP request.
func (t *Transaction) ContentType(value string) *Transaction {
	return t.Header(ContentType, value)
}

// UserAgent sets the User-Agent header of the HTTP request.
func (t *Transaction) UserAgent(value string) *Transaction {
	return t.Header(UserAgent, value)
}

// Query adds a name/value pair to the URL query string, keeping any earlier value with the same name.
func (t *Transaction) Query(name string, value string) *Transaction {

	// RULE: Writing to a nil map panics, and a Transaction that did not come from New has no map
	if t.query == nil {
		t.query = make(url.Values)
	}

	t.query.Add(name, value)
	return t
}

// Form adds a name/value pair to the form data to be sent to the remote server.
func (t *Transaction) Form(name string, value string) *Transaction {

	// RULE: Writing to a nil map panics, and a Transaction that did not come from New has no map
	if t.form == nil {
		t.form = make(url.Values)
	}

	t.form.Add(name, value)
	return t.ContentType(ContentTypeForm)
}

// Body sets the request body, to be encoded as plain text
func (t *Transaction) Body(value string) *Transaction {
	t.body = value

	if t.isContentTypeEmpty() {
		t.ContentType(ContentTypePlain)
	}
	return t
}

// JSON sets the request body, to be encoded as JSON.
func (t *Transaction) JSON(value any) *Transaction {
	t.body = value

	if t.isContentTypeEmpty() {
		t.ContentType(ContentTypeJSON)
	}
	return t
}

// XML sets the request body, to be encoded as XML.
func (t *Transaction) XML(value any) *Transaction {
	t.body = value

	if t.isContentTypeEmpty() {
		t.ContentType(ContentTypeXML)
	}
	return t
}

// isContentTypeEmpty returns true if the Content-Type header has not been set.
func (t *Transaction) isContentTypeEmpty() bool {
	return t.header[ContentType] == ""
}

// With lets you add remote.Options to the transaction. Options modify
// transaction data before and after it is sent to the remote server.
func (t *Transaction) With(options ...Option) *Transaction {
	t.options = append(t.options, options...)
	return t
}

// AllowHosts restricts this transaction to the named hosts. When set, Send
// returns an error before contacting the server if the request URL's host is not
// in the list. This guards against requests to unexpected servers, for instance
// when the URL is user-supplied.
//
// An entry may name a bare hostname ("example.com"), which matches that host on
// any port, or a hostname and port ("example.com:8080"), which matches only that
// port. Matching is case-insensitive.
func (t *Transaction) AllowHosts(hosts ...string) *Transaction {
	for _, host := range hosts {
		t.allowedHosts = append(t.allowedHosts, strings.ToLower(host))
	}
	return t
}

// AllowPrivateIPs controls whether the transaction may connect to non-public IP
// addresses (loopback, private, link-local, etc.). The default is FALSE, so such
// addresses are blocked to guard against SSRF: Send returns an error if the
// request (or any redirect) resolves to one. Set it to TRUE to permit them — for
// instance, when intentionally calling an internal or localhost service.
func (t *Transaction) AllowPrivateIPs(value bool) *Transaction {
	t.allowPrivateIPs = value
	return t
}

// MaxResponseSize sets the maximum number of bytes that will be read from the
// response body. A response larger than this causes Send to return an error,
// preventing an untrusted server from exhausting memory. The default is 1GB.
// A value of zero or less restores the default.
func (t *Transaction) MaxResponseSize(bytes int64) *Transaction {
	t.maxResponseSize = bytes
	return t
}

// WithContext attaches a context to the transaction, used to cancel the request or to apply a
// deadline shorter than the one-minute limit on every request.
func (t *Transaction) WithContext(ctx context.Context) *Transaction {

	// buildClient applies defaultTimeout to the http.Client regardless, so a context can
	// only shorten a request, never lengthen it. With no context, that default is the bound.
	t.ctx = ctx
	return t
}

// Result sets the object for parsing HTTP success responses
func (t *Transaction) Result(object any) *Transaction {
	t.success = object
	return t
}

// Error sets the object for parsing HTTP error responses
func (t *Transaction) Error(object any) *Transaction {
	t.failure = object
	return t
}

// Send executes the transaction, sending the request to the remote server.
func (t *Transaction) Send() error {

	const location = "remote.Transaction.Send"

	// onBeforeRequest modifies the transaction before an http.Request is created
	if err := t.onBeforeRequest(); err != nil {
		return derp.Wrap(err, location, "Error in BeforeRequest option")
	}

	// Resolve the request context (applying the default timeout if none was set).
	ctx, cancel := t.requestContext()
	defer cancel()

	// Assemble the HTTP request from the transaction data
	request, err := t.assembleRequest(ctx)

	if err != nil {
		return derp.Wrap(err, location, "Creating HTTP request")
	}

	t.request = request

	// Send the request (or use a response substituted by a ModifyRequest option).
	if err := t.executeRequest(); err != nil {
		return derp.Wrap(err, location, "Sending request")
	}

	// A response must exist past this point; guard so we never dereference a nil.
	if t.response == nil {
		return derp.Internal(location, "No response received from server")
	}

	// onAfterRequest modifies the response received from the server. It may
	// replace response.Body with a wrapper, so the body is not closed until
	// after this runs -- see the deferred Close below.
	if err := t.onAfterRequest(t.response); err != nil {

		// The deferred Close is not registered yet, so release the body here.
		t.closeResponseBody()

		err = derp.WrapHTTPError(err, t.request, t.response)
		err = derp.Wrap(err, location, "Building options.Response", derp.WithInternal())
		return err
	}

	// Close the response body when we're done, to release the underlying
	// connection. ResponseBody (below) buffers the body in memory and swaps in a
	// re-readable NopCloser, so closing the original here does not prevent
	// callers from reading the response afterward.
	//
	// RULE: the body is captured NOW, after AfterRequest has installed any
	// wrapper but before ResponseBody swaps in its NopCloser. Reading
	// t.response.Body inside the deferred function instead would close that
	// NopCloser and leak the real connection.
	if body := t.response.Body; body != nil {
		defer func() {
			_ = body.Close()
		}()
	}

	// Read the body of the response. This is the in-package path, so it borrows the
	// transaction's buffer instead of copying a body that only gets decoded.
	body, err := t.responseBody()

	if err != nil {
		err = derp.WrapHTTPError(err, t.request, t.response)
		err = derp.Wrap(err, location, "Reading response body", derp.WithInternal())
		return err
	}

	// Decode the response body into the success or failure object.
	if err := t.processResponse(body); err != nil {
		return derp.Wrap(err, location, "Processing response")
	}

	// Glorious success.
	return nil
}

// closeResponseBody closes the current response body, if there is one. It is
// used on error paths that return before the deferred Close is registered.
func (t *Transaction) closeResponseBody() {

	if t.response == nil {
		return
	}

	if t.response.Body == nil {
		return
	}

	_ = t.response.Body.Close()
}

// processResponse decodes the (already-read) response body into the transaction's
// success or failure object, based on the response status code. A non-2xx status
// always yields an error.
func (t *Transaction) processResponse(body []byte) error {

	const location = "remote.Transaction.processResponse"

	// A non-2xx status is an error; decode the body into the failure object if one is set.
	if statusCode := t.statusCode(); (statusCode < 200) || (statusCode > 299) {

		if t.failure != nil {
			if err := t.decodeResponseBody(body, t.failure); err != nil {
				err = derp.WrapHTTPError(err, t.request, t.response)
				return derp.Wrap(err, location, "Parsing error response", derp.WithInternal())
			}
		}

		return derp.NewHTTPError(t.request, t.response)
	}

	// Otherwise this is a success; decode the body into the success object.
	if err := t.decodeResponseBody(body, t.success); err != nil {

		// RULE: No second HTTPError, and no code override.  Every decode failure already carries
		// the transaction and sets its own code; a second HTTPError would report the 2xx AS the code.
		return derp.Wrap(err, location, "Processing response body")
	}

	// Two hundred and OK
	return nil
}

// executeRequest sends the assembled request to the remote server, storing the
// result in t.response. A ModifyRequest option may substitute its own response,
// in which case the network is not contacted.
func (t *Transaction) executeRequest() error {

	const location = "remote.Transaction.executeRequest"

	// RULE: A ModifyRequest option may refuse the request. A refusal is not an answer from the
	// remote server, so it reaches no OnError hook.
	replacedResponse, err := t.onModifyRequest(t.request)

	if err != nil {
		return derp.Wrap(err, location, "Request refused by ModifyRequest option")
	}

	// A ModifyRequest option may replace the response; if so, use it and skip the network.
	if replacedResponse != nil {
		t.response = replacedResponse
		return nil
	}

	// Otherwise, send the request to the remote server using the assembled client.
	t.response, err = t.buildClient().Do(t.request)

	if err != nil {

		// Let each OnError option see the failure as the client returned it, before it is wrapped
		err = t.onError(t.request, err)

		// RULE: A request that remote refused itself keeps its 403, so that no caller retries it.
		// Every other failure is a 500: the server was not reached, and may be on a later attempt.
		if derp.IsForbidden(err) {
			err = derp.WrapHTTPError(err, t.request, t.response)
			return derp.Wrap(err, location, "Request refused", derp.WithForbidden())
		}

		err = derp.WrapHTTPError(err, t.request, t.response)
		return derp.Wrap(err, location, "Sending HTTP request", derp.WithInternal())
	}

	return nil
}

// requestContext returns the context for this request and a cancel function that
// must always be called. A caller-supplied context (via WithContext) is used as
// is; otherwise a background context bounded by defaultTimeout is used.
func (t *Transaction) requestContext() (context.Context, context.CancelFunc) {

	if t.ctx != nil {
		return context.WithCancel(t.ctx)
	}

	return context.WithTimeout(context.Background(), defaultTimeout)
}

// buildClient assembles the http.Client used to execute the request. The base
// transport blocks non-public IPs unless AllowPrivateIPs is set; any
// WithRoundTripper middleware wraps that base, so the guard stays underneath.
func (t *Transaction) buildClient() *http.Client {

	// Start from the shared base transport (SSRF-hardened unless private IPs are allowed)...
	transport := baseTransport(t.allowPrivateIPs)

	// ...then layer this transaction's caller-supplied middleware on top, if any.
	if t.roundTripper != nil {

		// RULE: Ignore a nil result. The http.Client would replace it with http.DefaultTransport,
		// which has no private-IP guard.
		if wrapped := t.roundTripper(transport); !isNil(wrapped) {
			transport = wrapped
		}
	}

	return &http.Client{
		Timeout:       defaultTimeout,
		Transport:     transport,
		CheckRedirect: t.checkRedirect,
	}
}

// checkRedirect is the http.Client CheckRedirect policy. It caps the redirect
// chain and re-applies the host allow-list to every redirect target.
func (t *Transaction) checkRedirect(request *http.Request, via []*http.Request) error {

	const location = "remote.Transaction.checkRedirect"

	// The allow-list is re-checked per hop so that an allow-listed server cannot
	// bounce the request to a host that is not on the list. The private-IP guard needs
	// no such treatment -- it re-runs on its own, because it lives in the dialer.

	// RULE: A redirect chain has to end somewhere.
	if len(via) >= maxRedirects {
		return derp.BadRequest(location, "Too many redirects")
	}

	// RULE: Every hop must land on an allow-listed host.
	if !t.hostIsAllowed(request.URL) {
		return derp.Forbidden(location, "Redirect to host not in the allow-list", request.URL.Host)
	}

	// Follow that car!
	return nil
}

// assembleRequest validates the transaction and builds the http.Request that
// will be sent to the remote server, bound to the given context.
func (t *Transaction) assembleRequest(ctx context.Context) (*http.Request, error) {

	const location = "remote.Transaction.assembleRequest"

	var bodyReader io.Reader

	// Assemble BearCap URLs, if needed.
	if err := t.assembleBearCap(); err != nil {
		return nil, derp.Wrap(err, location, "Assembling BearCap", derp.WithInternal())
	}

	// Validate the URL before we try to send a request.
	if err := uri.ValidateURL(t.url); err != nil {
		return nil, derp.Wrap(err, location, "Invalid URL", redact.URLString(t.url), derp.WithInternal())
	}

	// If an allow-list is set, confirm the (post-BearCap) host is permitted.
	if err := t.validateAllowedHosts(); err != nil {
		return nil, derp.Wrap(err, location, "Host is not allowed", redact.URLString(t.url))
	}

	// Encode the request body -- every method except GET may carry one.
	if t.method != http.MethodGet {

		body, err := t.RequestBody()

		if err != nil {
			return nil, derp.Wrap(err, location, "Creating Request Body", derp.WithInternal())
		}

		bodyReader = bytes.NewReader(body)
	}

	// Create the HTTP client request, bound to the resolved context.
	result, err := http.NewRequestWithContext(ctx, t.method, t.RequestURL(), bodyReader)

	if err != nil {
		return nil, derp.Wrap(err, location, "Creating HTTP request", derp.WithInternal())
	}

	// Copy the transaction's headers onto the request.
	for key, value := range t.header {
		result.Header.Add(key, value)
	}

	// Ready for launch
	return result, nil
}

// validateAllowedHosts confirms that the request URL's host is in the
// transaction's allow-list. An empty allow-list permits any host.
func (t *Transaction) validateAllowedHosts() error {

	const location = "remote.Transaction.validateAllowedHosts"

	if len(t.allowedHosts) == 0 {
		return nil
	}

	parsed, err := url.Parse(t.url)

	if err != nil {
		return derp.Wrap(redact.URLError(err), location, "Parsing URL", derp.WithInternal())
	}

	if t.hostIsAllowed(parsed) {
		return nil
	}

	return derp.Forbidden(location, "Host is not in the allow-list", parsed.Host)
}

// hostIsAllowed reports whether the given URL satisfies the transaction's host
// allow-list. An empty allow-list permits any host. Matching is case-insensitive.
func (t *Transaction) hostIsAllowed(value *url.URL) bool {

	// RULE: An empty allow-list places no restriction on the host.
	if len(t.allowedHosts) == 0 {
		return true
	}

	// RULE: A nil URL can never be matched against the list.
	if value == nil {
		return false
	}

	hostname := strings.ToLower(value.Hostname())

	// An allow-list entry with no port matches this host on ANY port.
	if slices.Contains(t.allowedHosts, hostname) {
		return true
	}

	// An entry that names a port must match it exactly.
	port := portOrDefault(value)

	if port == "" {
		return false
	}

	return slices.Contains(t.allowedHosts, net.JoinHostPort(hostname, port))
}

// portOrDefault returns the URL's port, falling back to the default port for its
// scheme, or "" when the scheme has no default.
func portOrDefault(value *url.URL) string {

	// An explicitly-spelled port always wins.
	if port := value.Port(); port != "" {
		return port
	}

	// Otherwise infer it from the scheme, so that an allow-list entry of
	// "example.com:443" still matches an https URL that omits the default port.
	switch strings.ToLower(value.Scheme) {

	case "http":
		return "80"

	case "https":
		return "443"
	}

	return ""
}

// assembleBearCap pre-processes special bearer capability URLs.
// And of course, there's no "actual" documentation for this, so we're just going to use
// https://docs.joinmastodon.org/spec/bearcaps/ as the canonical source.
func (t *Transaction) assembleBearCap() error {

	const location = "remote.Transaction.assembleBearCap"

	// BearCap URLs are special.  They are used to pass a token to a remote server,
	// so every error below reports the URL through redact.URLString
	if strings.HasPrefix(t.url, "bear:?") {

		// Split the URL into the bearcap "protocol" and the query string
		_, queryString, _ := strings.Cut(t.url, "?")

		values, err := url.ParseQuery(queryString)

		if err != nil {
			return derp.Wrap(err, location, "Invalid BearCap URL", redact.URLString(t.url))
		}

		// Validate the "u" parameter is present
		target := values.Get("u")

		if target == "" {
			return derp.Internal(location, "BearCap URL is required", redact.URLString(t.url))
		}

		// Validate the "t" parameter is present
		token := values.Get("t")

		if token == "" {
			return derp.Internal(location, "BearCap Token is required", redact.URLString(t.url))
		}

		// Set the correct values in the transaction.
		t.url = target
		t.Header("Authorization", "Bearer "+token)
	}

	// Success!!
	return nil
}

// statusCode returns the HTTP status code of the response, or zero if no
// response has been received.
func (t *Transaction) statusCode() int {

	if t.response != nil {
		return t.response.StatusCode
	}

	return 0
}
