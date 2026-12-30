# remote — Agent Notes

See [README.md](README.md) for the public API. These are the non-obvious rules.

## The SSRF guard is the DEFAULT, and it lives in the transport

`remote.Get`/`remote.Post` refuse to connect to non-public addresses (loopback, private, link-local incl. `169.254.169.254`, etc.) **unless** the caller sets `AllowPrivateIPs(true)`. The guard is `safeTransport`'s dialer (`guardedDialContext` → `publicIPs`), which resolves the host and dials a validated IP literal, so it is DNS-rebinding-safe and re-runs on every redirect hop. A raw `remote.Get(attackerURL)` is therefore already protected — do NOT "fix" a caller by routing it through some other guarded wrapper; there is nothing to add here.

## `baseTransport(allowPrivateIPs)` is the single source of truth — don't duplicate the branch

The `safeTransport`-vs-`http.DefaultTransport` decision exists in exactly one place. Both `NewHTTPClient` and `Transaction.buildClient` call `baseTransport`. If you add another client-construction path, call `baseTransport` too — never re-write `if allowPrivateIPs { DefaultTransport }`, or the two will drift on which transport guards a request.

## `NewHTTPClient` is for libraries that take an `*http.Client`, not a `Transaction`

Use it to hand the guarded transport to code you don't control — notably `golang.org/x/oauth2` via the `oauth2.HTTPClient` context key. The guard rides in the transport, so those libraries get full private-IP protection for free. Its `guardedRedirect` policy only caps the hop count (no host allow-list — standalone clients have none); the private-IP guard still fires per hop because it's in the dialer.

## `safeTransport` is a shared, pooled singleton — never mutate it

It is exported to callers only as a fresh `*http.Client` from `NewHTTPClient` (cheap wrapper, shared transport underneath) so connection pooling is preserved and no caller can disarm the guard by writing to a `*http.Transport` field. Keep it that way: hand out clients, not the transport.

## Body ownership: `Send` closes the OUTERMOST body, once

`Send` registers its deferred `Body.Close()` *after* `onAfterRequest` runs, capturing whatever body the hooks left in place. Two rules fall out of that, and both are easy to break:

- An `AfterRequest` hook that replaces `response.Body` **owns the reader it replaced** — its `Close` must close the wrapper's inner reader, or the connection leaks. `remote` closes only the outermost body.
- Do **not** "simplify" the deferred close to read `t.response.Body` at defer time. `ResponseBody` swaps in an `io.NopCloser` over an in-memory buffer once the body is read, so a late-binding close would close that no-op and leak the real connection on every request. The capture must stay between `onAfterRequest` and `ResponseBody`.

The error path out of `onAfterRequest` returns before the defer is registered, so it closes the body itself via `closeResponseBody`. `TestSend_ClosesAfterRequestWrapper` and `TestSend_ClosesResponseBodyWhenAfterRequestFails` pin both behaviors.

## `ResponseBody` copies; `responseBody` does not

The exported `ResponseBody` returns `bytes.Clone` of the buffer, so a caller owns what it hands back. The unexported `responseBody` returns the buffer itself, and is what `Send` and `ResponseBodyReader` call — neither writes to it, so neither should pay to duplicate a body that may be up to `MaxResponseSize` (1GB by default). Keep in-package readers on `responseBody`; anything crossing the package boundary goes through `ResponseBody`. `decodeResponseBody` clones separately for its `*[]byte` case, because that slice becomes the caller's result object.

## `AllowHosts` entries are port-optional, and the port is inferred from the scheme

A bare entry (`"example.com"`) matches any port; an entry with a port (`"example.com:8443"`) matches only that one. `hostIsAllowed` therefore takes the whole `*url.URL`, not a hostname string — it needs the scheme to fill in an omitted default port, so that `AllowHosts("example.com:443")` still matches `https://example.com/`. Don't "simplify" it back to a string parameter; the scheme is important.

## `RequestBody` replaces an `io.Reader` body with its bytes

Reading a stream consumes it, so `RequestBody` stores what it read back into `t.body`. Without that, the SECOND caller gets an empty body and no error — and there is more than one caller: `MarshalMap` (used to log or queue a transaction) reads the body, and so does `assembleRequest`. Marshalling a transaction for a log line before sending it would otherwise send an empty request. `TestRequestBody_ReaderIsRepeatable` pins this.

## `MarshalMap` shares its maps, and `UnmarshalMap` copies them

`MarshalMap` returns the transaction's own `header`, `query`, and `form` maps, so read them and do not write to them. `UnmarshalMap` clones each one, because `convert` returns its argument unchanged when the type already matches, and a restored transaction would otherwise write into its source. `TestUnmarshalMap_LeavesTheSourceAlone` pins this. An `UnmarshalJSON` error never carries its input, because the serialized headers can contain an `Authorization` value.

## A request body error never carries the body

A body can contain a password or a token, and a detail is uncapped, so neither `RequestBody` nor `assembleRequest` passes `t.body` to `derp.Wrap`. `TestSend_BodyErrorOmitsBody` pins this for each way that encoding can fail.

## Check a value with `isTooDeepForXML` before `xml.Marshal`

`encoding/xml` recurses without a limit, so a value that refers to itself overflows the stack, and `recover` cannot catch that. `encoding/json` returns an error for the same value. `isTooDeepForXML` ([xml.go](xml.go)) follows the fields that `encoding/xml` follows and refuses a path longer than `xmlMaxDepth`. Three rules keep the two in step:

- **Do not follow what `encoding/xml` skips.** A parent pointer tagged `xml:"-"`, an unexported field, and a type with its own `MarshalXML` or `MarshalText` are all safe, and following them would refuse a body that encodes correctly.
- **Follow an embedded pointer even when it is nil.** `type T struct{ *T }` overflows the stack from its type alone.
- **A caller's own `MarshalXML` is not checked,** so one that recurses forever still ends the process.

`xml_test.go` pins the first two.

## Check a result with `isEndlessForXML` before `xml.Unmarshal`

`encoding/xml` limits the depth of a document, but it takes some steps without reading any of it: it flattens embedded structs, and it follows pointers and slices to the value inside. A type that returns to itself by those steps alone, such as `type T struct{ *T }` or `type Tree []Tree`, overflows the stack or loops forever. `encoding/json` decodes both types, and the server chooses the content type, so a caller who expects JSON is exposed too. `isEndlessForXML` checks the type of the result, not its value:

- **A type that refers to itself through a named field is safe,** because each level needs another element. Lists and trees such as `struct{ Children []Node }` must still decode.
- **An unsafe type is refused wherever it appears,** even in a field that this document does not name.
- **A pointer that the caller already put inside an interface field is not checked.** Only an interface that is the result itself is.

## Two kinds of panic are accepted

These are recorded exceptions to the rule that no Go code may panic. Do not report them again.

- **A method called on a nil `*Transaction`.** `New`, `Get`, and the other constructors do not return nil, the zero value works, and a chained method has no error to return.
- **A panic inside a value that the caller supplied.** Examples are a struct that wraps a nil `io.Reader`, a nil pointer to a custom `fs.FS`, and a `MarshalJSON` method that panics. `remote` guards against a nil body, result, or middleware, and cannot see inside the caller's own type.

## Middleware that returns nil keeps the base transport

`http.Client` treats a nil `Transport` as `http.DefaultTransport`, which has no private-IP guard. `buildClient` therefore ignores a nil result from `WithRoundTripper`, including a nil pointer inside the interface. `TestBuildClient_NilMiddlewareKeepsTheGuard` pins this.

## `MaxResponseSize` is clamped below `MaxInt64`

`ResponseBody` reads `maxSize+1` bytes so it can tell "at the limit" from "over the limit". A caller passing `math.MaxInt64` to mean "no practical limit" would overflow that into a negative count, and `io.LimitReader` reads NOTHING when N is negative — every response would come back empty, with no error. The `min(maxSize, math.MaxInt64-1)` clamp is important; `TestMaxResponseSize_HugeLimitDoesNotOverflow` pins it.

## Decode errors never carry the result as a detail

`decodeResponseBody` passes neither the body nor the caller's result to `derp.Wrap`. A detail is uncapped, and a failed decode can leave the result holding most of the body: `json.Unmarshal` keeps filling fields past a type error, `xml.Unmarshal` fills elements before a late syntax error, and a failing `io.Writer` has already received it. Attaching the result turns a 256 KB page into a 267 KB error record. The only body content in these errors is the 4 KB excerpt in derp's `HTTPError`, and `TestDecodeResponseBody_FailureOmitsResult` pins this.

## A refusal that `remote` makes is a 403, and every other failed request is a 500

`executeRequest` gives a failed request a 500, because the server was not reached and a later attempt may reach it. A refusal is different: the private-IP guard (`publicIPs`) and the allow-list (`validateAllowedHosts`, and `checkRedirect` on each hop) return `derp.Forbidden`, and `executeRequest` keeps that 403 when it finds one in the client's error. A caller such as hannibal's delivery queue retries a 500 for a week and drops a 403 at once, so a refusal that read as a 500 was retried until its retries ran out. Three things follow:

- **A new refusal must be `derp.Forbidden`,** or it is retried. "Too many redirects" is a `BadRequest` and still reads as a 500; `TestSend_TooManyRedirectsIsAServerError` pins that until someone decides otherwise.
- **An `OnError` hook that returns a 403 is reported as a 403,** because the test reads the error after the hooks have run.
- **A host whose DNS names only private addresses is refused the same way,** although a later lookup could answer differently.

`refusal_test.go` pins each code.

## An error reports a URL through `redact`, never as it was given

A BearCap URL contains its token as `t=`, and any caller's URL can contain an API key in its query, so `Transaction` errors pass `t.url` through `redact.URLString` and a `*url.Error` through `redact.URLError`. `uri.ValidateURL` redacts the URL in its own errors, so its error is wrapped as it is. `TestBearCap_ErrorsOmitToken`, `TestAllowHosts_ErrorOmitsQueryValues`, and `TestAssembleRequest_InvalidURLOmitsCredentials` pin all three paths.

## The seam

SSRF hardening is centralized in [client.go](client.go) (`safeTransport`, `guardedDialContext`, `publicIPs`, `filterPublicIPs`, `baseTransport`). Public/non-public IP classification is delegated to `benpate/uri` (`uri.IsPublicIP`). To change what counts as "non-public," change it there, not here.

## `OnError` runs only when the client returns an error, and cannot clear the error

A response with any status code, 500 included, goes to `AfterRequest`. `OnError` is for a request that the HTTP client failed with an error, and `executeRequest` calls it with the client's raw error before `derp` wraps it, so a hook can still tell a timeout from a refused connection. Each hook receives the error the previous one returned. A hook that returns nil leaves the error as it was, because `Send` has no response to carry on with. A request that a `BeforeRequest` or `ModifyRequest` hook refused with an error was never sent, so neither `OnError` nor `AfterRequest` runs for it; when `ModifyRequest` returns an error and a response together, the error wins and `remote` closes the response body. Three cases are easy to miss, and `onerror_test.go` pins each:

- **A refused redirect reaches `OnError` with a response present.** When the chain passes the cap or leaves the allow-list, the client returns an error, and the transaction still holds the last redirect response with its body closed. The hook runs once for the whole chain.
- **`remote`'s own refusals reach it too.** A dial that the private-IP guard blocks looks like any other failed connection, so an option that counts failures counts it against the host.
- **A canceled context reaches it.** An option that counts failures should skip `context.Canceled`, which says nothing about the host. A URL that does not parse fails in `assembleRequest`, before anything is sent, and reaches no hook.
