package router

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime"
	"slices"
)

// HTTPError is an error that names the status the client sees. A handler
// returns one, and the error handler of the router writes it.
//
// Build one from a sentinel such as [ErrNotFound] rather than from scratch:
// the With methods each copy the receiver, so a package-level sentinel stays
// untouched.
type HTTPError struct {
	Status  int
	Message string
	Details any
	Err     error
}

// NewHTTPError builds an error for status with message. An empty message takes
// the standard text of the status.
func NewHTTPError(status int, message string) *HTTPError {
	if message == "" {
		message = http.StatusText(status)
	}
	return &HTTPError{Status: status, Message: message}
}

// Error reports the status, the message, and the wrapped cause when there is
// one.
func (e *HTTPError) Error() string {
	if e == nil {
		return "<nil *router.HTTPError>"
	}
	if e.Err != nil {
		return fmt.Sprintf("%d %s: %v", e.Status, e.Message, e.Err)
	}
	return fmt.Sprintf("%d %s", e.Status, e.Message)
}

// Unwrap reports the wrapped cause, which [HTTPError.WithError] sets.
func (e *HTTPError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

// Is reports whether target is an HTTPError of the same status, so
// errors.Is(err, [ErrNotFound]) matches any 404 this package builds. A target
// that only wraps an HTTPError does not match.
func (e *HTTPError) Is(target error) bool {
	t, ok := target.(*HTTPError)
	return ok && t != nil && e != nil && t.Status == e.Status
}

// WithMessage copies e with the message that format and args build. Without
// args, format is the message as it stands.
func (e *HTTPError) WithMessage(format string, args ...any) *HTTPError {
	c := *e
	if len(args) == 0 {
		c.Message = format
	} else {
		c.Message = fmt.Sprintf(format, args...)
	}
	return &c
}

// WithDetails copies e with details attached. [TextErrorHandler] writes
// a []FieldError one line per field, and leaves any other type to a handler
// that knows it. [JSONErrorHandler] and [ProblemErrorHandler] write any
// details as JSON, so they must hold nothing private.
func (e *HTTPError) WithDetails(details any) *HTTPError {
	c := *e
	c.Details = details
	return &c
}

// WithError copies e with err as its cause. The cause reaches the log, and it
// reaches the client only through an error handler with exposeCause set, such
// as [TextErrorHandler], [JSONErrorHandler] and [ProblemErrorHandler].
func (e *HTTPError) WithError(err error) *HTTPError {
	c := *e
	c.Err = err
	return &c
}

// FieldError names one field that failed to decode or to validate. The Bind
// methods list them in the Details of the error they return, and
// [FieldErrorsOf] reads them back.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error reports the field and its message.
func (e FieldError) Error() string { return e.Field + ": " + e.Message }

// FieldErrorsOf reports the fields err names, in order: a FieldError (or
// *FieldError), the []FieldError Details of an [HTTPError], or any of them
// joined with [errors.Join] or wrapped with %w. It is nil when err names none.
// The slice belongs to the caller.
func FieldErrorsOf(err error) []FieldError {
	switch e := err.(type) {
	case FieldError:
		return []FieldError{e}
	case *FieldError:
		if e == nil {
			return nil
		}
		return []FieldError{*e}
	case *HTTPError:
		if e == nil {
			return nil
		}
		// The Bind methods also wrap the same fields as the cause, so the
		// Details alone count them once.
		if fields, ok := e.Details.([]FieldError); ok && len(fields) > 0 {
			return slices.Clone(fields)
		}
	}
	switch e := err.(type) {
	case interface{ Unwrap() []error }:
		var out []FieldError
		for _, sub := range e.Unwrap() {
			out = append(out, FieldErrorsOf(sub)...)
		}
		return out
	case interface{ Unwrap() error }:
		return FieldErrorsOf(e.Unwrap())
	}
	return nil
}

// StatusCoder is an error of your own that names its status. [StatusOf] reads
// it, so a domain error reaches the client with the right status without
// being wrapped in an [HTTPError].
//
// Give a domain sentinel such as ErrForbidden of an access package a
// StatusCode method rather than mapping it inside the error handler: the
// error handler, the log of the router, [HTTPErrorOf] and every middleware
// that reads [StatusOf] then agree on its status.
type StatusCoder interface {
	error
	StatusCode() int
}

// The sentinel for each status this package builds. Return one as it stands,
// or copy it with [HTTPError.WithMessage], [HTTPError.WithDetails] or
// [HTTPError.WithError]. errors.Is matches on the status alone.
var (
	ErrBadRequest           = NewHTTPError(http.StatusBadRequest, "")
	ErrUnauthorized         = NewHTTPError(http.StatusUnauthorized, "")
	ErrPaymentRequired      = NewHTTPError(http.StatusPaymentRequired, "")
	ErrForbidden            = NewHTTPError(http.StatusForbidden, "")
	ErrNotFound             = NewHTTPError(http.StatusNotFound, "")
	ErrMethodNotAllowed     = NewHTTPError(http.StatusMethodNotAllowed, "")
	ErrConflict             = NewHTTPError(http.StatusConflict, "")
	ErrGone                 = NewHTTPError(http.StatusGone, "")
	ErrPayloadTooLarge      = NewHTTPError(http.StatusRequestEntityTooLarge, "")
	ErrUnsupportedMediaType = NewHTTPError(http.StatusUnsupportedMediaType, "")
	ErrUnprocessableEntity  = NewHTTPError(http.StatusUnprocessableEntity, "")
	ErrTooManyRequests      = NewHTTPError(http.StatusTooManyRequests, "")
	ErrInternalServerError  = NewHTTPError(http.StatusInternalServerError, "")
	ErrNotImplemented       = NewHTTPError(http.StatusNotImplemented, "")
	ErrBadGateway           = NewHTTPError(http.StatusBadGateway, "")
	ErrServiceUnavailable   = NewHTTPError(http.StatusServiceUnavailable, "")
	ErrGatewayTimeout       = NewHTTPError(http.StatusGatewayTimeout, "")
)

// DefaultStackSize is how many bytes of stack [PanicError] records.
const DefaultStackSize = 8 << 10

// PanicValue is the value a handler panicked with, and the stack at that
// moment. [PanicError] wraps one in an [ErrInternalServerError]. Its Error
// leaves the stack out, so an error handler that exposes the cause shows the
// value alone; the log of the router adds the stack as the "stack" attribute.
type PanicValue struct {
	Value any
	Stack []byte
	Err   error
}

// Error reports the panic value, without the stack.
func (e *PanicValue) Error() string {
	return fmt.Sprintf("panic: %v", e.Value)
}

// Unwrap reports the panic value as an error. A panic with a value that is not
// an error is wrapped in one built from its printed form.
func (e *PanicValue) Unwrap() error { return e.Err }

// PanicError turns the result of recover into an [ErrInternalServerError] that
// carries a [PanicValue]. It records stackSize bytes of stack: zero takes
// [DefaultStackSize], and a negative size records none.
func PanicError(recovered any, stackSize int) *HTTPError {
	var stack []byte
	if stackSize >= 0 {
		if stackSize == 0 {
			stackSize = DefaultStackSize
		}
		buf := make([]byte, stackSize)
		stack = buf[:runtime.Stack(buf, false)]
	}

	cause, ok := recovered.(error)
	if !ok {
		cause = errors.New(fmt.Sprint(recovered))
	}
	return ErrInternalServerError.WithError(&PanicValue{
		Value: recovered,
		Stack: stack,
		Err:   cause,
	})
}

// StatusOf reports the status that err asks for: the status of an [HTTPError],
// the status of a [StatusCoder], 413 for an [http.MaxBytesError], 499 for an
// error that is [context.Canceled], 200 for a nil error, and 500 for anything
// else. 499 is the status nginx logs for a client that went away, so a
// disconnect does not count as a 5xx. The HTTPError is the first in the tree
// of err that is not a typed nil.
func StatusOf(err error) int {
	if err == nil {
		return http.StatusOK
	}
	if he, ok := httpErrorOf(err); ok {
		// The fields are exported, so a caller can build one with no status.
		if he.Status != 0 {
			return he.Status
		}
		return http.StatusInternalServerError
	}
	if sc, ok := errors.AsType[StatusCoder](err); ok {
		if status := sc.StatusCode(); status != 0 {
			return status
		}
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return http.StatusRequestEntityTooLarge
	}
	if errors.Is(err, context.Canceled) {
		return statusClientClosedRequest
	}
	return http.StatusInternalServerError
}

// statusClientClosedRequest has no constant in net/http and no text there.
const statusClientClosedRequest = 499

// httpErrorOf reports the first *HTTPError in the tree of err that is not nil.
// It walks the tree as [errors.As] does, depth first, and passes over a typed
// nil, which has no fields to read, so a real one after it still counts.
func httpErrorOf(err error) (*HTTPError, bool) {
	for err != nil {
		if he, ok := err.(*HTTPError); ok && he != nil {
			return he, true
		}
		if x, ok := err.(interface{ As(any) bool }); ok {
			var he *HTTPError
			if x.As(&he) && he != nil {
				return he, true
			}
		}
		switch x := err.(type) {
		case interface{ Unwrap() error }:
			err = x.Unwrap()
		case interface{ Unwrap() []error }:
			for _, e := range x.Unwrap() {
				if he, ok := httpErrorOf(e); ok {
					return he, true
				}
			}
			return nil, false
		default:
			return nil, false
		}
	}
	return nil, false
}

// ResolveStatus reports the status that went out. A response that already
// wrote its header keeps that status, whatever err asks for; otherwise the
// answer is [StatusOf].
func ResolveStatus(res *Response, err error) int {
	if res != nil && res.Status != 0 {
		return res.Status
	}
	return StatusOf(err)
}

// HTTPErrorOf reports the [HTTPError] the client is answered with: the one
// inside err, or one with the status of [StatusOf], its standard text, and err
// as the cause. A nil err gives nil. A typed nil *HTTPError is passed over,
// and one alone counts as a plain error.
//
// Status is never 0. An empty Message takes the standard text of the status,
// which is itself empty for a status net/http does not name, such as 499.
//
// The result may be err's own HTTPError or a package sentinel, so change it
// only through a With method.
func HTTPErrorOf(err error) *HTTPError {
	if err == nil {
		return nil
	}
	he, ok := httpErrorOf(err)
	if !ok {
		status := StatusOf(err)
		return &HTTPError{Status: status, Message: http.StatusText(status), Err: err}
	}
	if he.Status != 0 && he.Message != "" {
		return he
	}
	// The fields are exported, so a caller can build one with no status or no
	// message. Fix a copy rather than the caller's error.
	c := *he
	if c.Status == 0 {
		c.Status = http.StatusInternalServerError
	}
	if c.Message == "" {
		c.Message = http.StatusText(c.Status)
	}
	return &c
}

// ErrorHandlerFunc writes the answer for a handler that returned an error, and
// returns the error of that write. [Router.ErrorHandler] installs one.
//
// The router calls it at most once per request, and never for a response
// that already committed or for a client that went away (see [ClientGone]). The
// router logs the failure itself, and answers a bare 500 when the handler
// returns an error having written nothing.
type ErrorHandlerFunc[C Context] func(c C, err error) error

// TextErrorHandler writes the status and the message of [HTTPErrorOf] as
// plain text, one line per [FieldError] in its Details. It is the error
// handler of a router that installs none, as TextErrorHandler(false).
//
// With exposeCause set, the wrapped cause follows the message in the body,
// which suits a development server and leaks internals anywhere else. The
// cause of a panic shows the panic value, never the stack.
//
// It is a plain writer: called directly, it neither logs nor checks for a
// committed response. The router does both around every error handler.
func TextErrorHandler[C Context](exposeCause bool) ErrorHandlerFunc[C] {
	return func(c C, err error) error { return writeText(c.base(), err, exposeCause) }
}

// defaultErrorHandler answers for [HandleError] outside a router.
var defaultErrorHandler = TextErrorHandler[Context](false)

// ErrorBody is the object [JSONErrorHandler] writes under "error". Details is
// the Details of the [HTTPError], such as the []FieldError of a failed
// [Base.Bind], and it is left out when nil. Cause is the text of the wrapped
// cause, set only by JSONErrorHandler(true) and left out when empty.
type ErrorBody struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Details any    `json:"details,omitzero"`
	Cause   string `json:"cause,omitzero"`
}

type errorEnvelope struct {
	Error ErrorBody `json:"error"`
}

// JSONErrorHandler writes err as {"error": [ErrorBody]} with the status, the
// message and the details of [HTTPErrorOf]. With exposeCause set, the text of
// the wrapped cause goes in Cause, which suits a development server and leaks
// internals anywhere else; the cause of a panic shows the panic value, never
// the stack. Install it on an API host or prefix with [Router.ErrorHandler],
// rather than branching on the host inside one handler.
//
// Like [TextErrorHandler], it neither logs nor checks for a committed response
// when called directly.
func JSONErrorHandler[C Context](exposeCause bool) ErrorHandlerFunc[C] {
	return func(c C, err error) error { return writeJSON(c.base(), err, exposeCause) }
}

func writeJSON(b *Base, err error, exposeCause bool) error {
	he := HTTPErrorOf(err)
	if he == nil {
		return nil
	}
	body := errorEnvelope{ErrorBody{Status: he.Status, Message: he.Message, Details: he.Details}}
	if exposeCause && he.Err != nil {
		body.Error.Cause = he.Err.Error()
	}
	return writeErrorBody(b, he.Status, MIMEApplicationJSONCharsetUTF8, body)
}

// writeErrorBody encodes body and writes it as the error response with
// contentType, forcing the type and dropping the headers of the failed
// handler. A body that does not encode writes nothing.
func writeErrorBody(b *Base, status int, contentType string, body any) error {
	if !validStatus(status) {
		return errInvalidStatus(status)
	}
	buf, err := marshalPooled(body, b.jsonOptions(nil))
	if err != nil {
		return ErrInternalServerError.WithError(fmt.Errorf("router: encode the error body: %w", err))
	}
	defer putBuf(buf)
	h := b.res.Header()
	ResetForError(h)
	// The failed handler may have set a Content-Type of its own.
	h[HeaderContentType] = typeValue(contentType)
	return b.Blob(status, contentType, buf.Bytes())
}

var noSniff = []string{"nosniff"}

// ResetForError removes from h the headers that describe the body of a failed
// handler and would lie about an error body: Content-Length,
// Content-Disposition, Content-Encoding, ETag, Last-Modified and
// Cache-Control. It also sets X-Content-Type-Options to nosniff, as
// [http.Error] does.
//
// [TextErrorHandler], [JSONErrorHandler] and [ProblemErrorHandler] call it
// before they write. Call it first in an error handler of your own, with
// c.Response().Header() or the header you hold, so an error does not go
// out with the cache lifetime or the file name of the response that failed.
// It leaves Content-Type to the caller.
func ResetForError(h http.Header) {
	// A fresh header has nothing to drop, and each delete of a missing key
	// still hashes it: skipping them keeps a bare 404 cheap.
	if len(h) > 0 {
		delete(h, HeaderContentLength)
		delete(h, HeaderContentDisposition)
		delete(h, HeaderContentEncoding)
		delete(h, canonicalETag) // h.Del would canonicalize on every call.
		delete(h, HeaderLastModified)
		delete(h, HeaderCacheControl)
	}
	h[HeaderXContentTypeOptions] = noSniff
}

// canonicalETag is the key net/http stores [HeaderETag] under.
const canonicalETag = "Etag"

func writeText(b *Base, err error, exposeCause bool) error {
	he := HTTPErrorOf(err)
	if he == nil {
		return nil
	}
	if !validStatus(he.Status) {
		return errInvalidStatus(he.Status)
	}

	// Plain text, always. A handler that wants JSON or HTML for its errors
	// says so in its own ErrorHandler, which knows what its clients read.
	h := b.res.Header()
	ResetForError(h)
	h[HeaderContentType] = typeText
	b.res.WriteHeader(he.Status)
	if b.req.Method == http.MethodHead {
		return nil
	}
	if _, err := b.res.WriteString(he.Message); err != nil {
		return err
	}
	// Field errors say which field failed, which is the useful half of a
	// binding failure, so they get a line each rather than being dropped.
	if fields, ok := he.Details.([]FieldError); ok {
		for _, f := range fields {
			if _, err := b.res.WriteString("\n" + f.Error()); err != nil {
				return err
			}
		}
	}
	if exposeCause && he.Err != nil {
		_, err := b.res.WriteString("\n\n" + he.Err.Error())
		return err
	}
	return nil
}

// Problem is the object [ProblemErrorHandler] writes, an RFC 9457 problem
// details document. Errors holds the []FieldError of the Details, and Details
// any other Details; Cause is the text of the wrapped cause, set only by
// ProblemErrorHandler(true). Each is left out when empty.
type Problem struct {
	Type     string       `json:"type"`
	Title    string       `json:"title,omitzero"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitzero"`
	Instance string       `json:"instance,omitzero"`
	Errors   []FieldError `json:"errors,omitzero"`
	Details  any          `json:"details,omitzero"`
	Cause    string       `json:"cause,omitzero"`
}

// ProblemErrorHandler writes err as an RFC 9457 problem details document with
// the media type application/problem+json. The type is "about:blank", the
// title is the standard text of the status, the detail is the message of
// [HTTPErrorOf], and the instance is the path of the request. A []FieldError in
// the Details goes in the "errors" member; any other Details goes in "details",
// so it must hold nothing private. With exposeCause set, the text of the
// wrapped cause goes in "cause", which suits a development server and leaks
// internals anywhere else.
//
// Like [JSONErrorHandler], it removes the headers of the failed handler first
// (see [ResetForError]), sends no body to a HEAD request, and neither logs nor
// checks for a committed response when called directly.
func ProblemErrorHandler[C Context](exposeCause bool) ErrorHandlerFunc[C] {
	return func(c C, err error) error {
		b := c.base()
		he := HTTPErrorOf(err)
		if he == nil {
			return nil
		}
		p := Problem{
			Type:     "about:blank",
			Title:    http.StatusText(he.Status),
			Status:   he.Status,
			Detail:   he.Message,
			Instance: b.req.URL.EscapedPath(),
		}
		if fields, ok := he.Details.([]FieldError); ok {
			p.Errors = fields
		} else {
			p.Details = he.Details
		}
		if exposeCause && he.Err != nil {
			p.Cause = he.Err.Error()
		}
		return writeErrorBody(b, he.Status, MIMEApplicationProblemJSON, p)
	}
}

// HandleError answers err now with the error handler that owns the request,
// so a middleware that calls it after next reads the final Response.Status
// and Size. The router then skips its own call. A nil err, or a call after the
// error was answered, does nothing. Outside a router, on a context from
// [NewBase], it answers with TextErrorHandler(false).
//
// Like the router, HandleError logs the failure, and skips the error handler
// for a response that already committed and for a client that went away (see
// [ClientGone]).
//
// HandleError panics if c is not the context type of the router that serves
// it, such as the *Base inside an application context.
func HandleError(c Context, err error) {
	if err == nil {
		return
	}
	b := c.base()
	if b.errorHandled {
		return
	}
	if answer := b.opts().answer; answer != nil {
		answer(c, err)
		return
	}
	answerError(c, err, defaultErrorHandler)
}

// answerError is the error pipeline of a request: the guard, the handler,
// then the log.
func answerError[C Context](c C, err error, h ErrorHandlerFunc[C]) {
	b := c.base()
	// The flag goes up before h runs, so an h that calls HandleError does not
	// recurse. A pooled router lowers it again on release.
	b.errorHandled = true
	committedBefore := b.res.Committed
	// No one reads an answer to a client that went away, and an error handler
	// that renders would fail on the canceled context. Only the context of the
	// request says the client left: an error that is context.Canceled on a
	// live request is a sub-context the server canceled, such as an errgroup
	// sibling or a pool that closed, and the client still waits for an answer.
	gone := errors.Is(b.req.Context().Err(), context.Canceled)
	if !gone {
		err = liveCanceled(err)
	}
	he, isHTTP := httpErrorOf(err)
	if !committedBefore && !gone {
		runErrorHandler(c, err, h)
	}
	logFailure(b, err, he, isHTTP, committedBefore, gone)
}

// liveCanceled makes err a 500 when it is [context.Canceled] with nothing in
// it that names a status: on a live request, [StatusOf] would report 499 and
// the error handler would answer the waiting client with it. An [HTTPError] or
// a [StatusCoder] keeps its status.
func liveCanceled(err error) error {
	if StatusOf(err) != statusClientClosedRequest {
		return err
	}
	if _, ok := httpErrorOf(err); ok {
		return err
	}
	if sc, ok := errors.AsType[StatusCoder](err); ok && sc.StatusCode() != 0 {
		return err
	}
	return ErrInternalServerError.WithError(err)
}

// runErrorHandler runs h and answers a bare 500 when h fails before it wrote
// anything: a panic, or an error returned with nothing written.
func runErrorHandler[C Context](c C, err error, h ErrorHandlerFunc[C]) {
	b := c.base()
	defer func() {
		rec := recover()
		if rec == nil {
			return
		}
		if rec == http.ErrAbortHandler {
			panic(rec)
		}
		b.Logger().ErrorContext(b.req.Context(), "router: the error handler panicked",
			slog.Any("panic", rec), slog.Any("error", err))
		if !b.res.Committed {
			ResetForError(b.res.Header())
			b.res.WriteHeader(http.StatusInternalServerError)
		}
	}()
	herr := h(c, err)
	switch {
	case herr == nil:
	case b.res.Committed:
		b.Logger().DebugContext(b.req.Context(), "router: the error handler could not finish its answer",
			slog.Any("handler_error", herr), slog.Any("error", err))
	default:
		b.Logger().ErrorContext(b.req.Context(), "router: the error handler failed",
			slog.Any("handler_error", herr), slog.Any("error", err))
		ResetForError(b.res.Header())
		b.res.WriteHeader(http.StatusInternalServerError)
	}
}

// logFailure logs err with the status that went out: the one the error
// handler wrote, or the one err asks for when the response committed before.
// A bare HTTPError under 500 is an answer, not a failure, so it goes unlogged.
// A client that went away is logged at debug as 499.
//
// he and isHTTP are httpErrorOf(err), and gone is [ClientGone], which the
// caller has.
func logFailure(b *Base, err error, he *HTTPError, isHTTP, committedBefore, gone bool) {
	var status int
	switch {
	case !committedBefore && b.res.Committed:
		status = b.res.Status
	case isHTTP && he.Status != 0:
		status = he.Status
	default:
		status = StatusOf(err)
	}
	if isHTTP && he.Err == nil && status < http.StatusInternalServerError {
		return
	}

	level := slog.LevelError
	switch {
	case gone:
		status = statusClientClosedRequest
		level = slog.LevelDebug
	case status < http.StatusBadRequest:
		// The error handler turned the error into a redirect or a success.
		return
	case status < http.StatusInternalServerError:
		level = slog.LevelWarn
	}
	attrs := []any{
		slog.String("method", b.req.Method),
		slog.String("path", b.req.URL.Path),
		slog.String("route", b.RoutePattern()),
		slog.Int("status", status),
		slog.Any("error", err),
	}
	// The text of a panic leaves the stack out, so the log adds it.
	if pv, ok := errors.AsType[*PanicValue](err); ok && len(pv.Stack) > 0 {
		attrs = append(attrs, slog.String("stack", string(pv.Stack)))
	}
	b.Logger().Log(b.req.Context(), level, "router: request failed", attrs...)
}
