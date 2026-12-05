package httperr

import (
	"fmt"
	"net/http"
	"slices"

	"github.com/raf555/scraper/pkg/http/server/response"
)

type HTTPError struct {
	inner   error
	code    int
	msg     string
	errData []response.ErrorData
}

func (h *HTTPError) Error() string {
	if h.inner == nil {
		return fmt.Sprintf("http error %d: %s", h.code, h.msg)
	}

	return fmt.Sprintf("http error %d: %s: %s", h.code, h.msg, h.inner.Error())
}

func (h *HTTPError) Unwrap() error {
	return h.inner
}

func (h *HTTPError) HTTPStatusCode() int {
	return h.code
}

func (h *HTTPError) HTTPResponseMessage() string {
	return h.msg
}

func (h *HTTPError) AddErrorData(e ...response.ErrorData) {
	if len(e) == 0 {
		return
	}

	if h.errData == nil {
		h.errData = make([]response.ErrorData, 0, len(e))
	}

	h.errData = slices.Grow(h.errData, len(e))
	h.errData = append(h.errData, e...)
}

func (h *HTTPError) ErrorData() []response.ErrorData {
	return h.errData
}

func New(code int, message string) *HTTPError {
	return Wrap(nil, code, message)
}

func Newf(code int, message string, args ...any) *HTTPError {
	return Wrapf(nil, code, message, args...)
}

func Wrap(err error, code int, message string) *HTTPError {
	return &HTTPError{
		inner: err,
		code:  code,
		msg:   message,
	}
}

// Wrapf wraps err with an HTTP status code and formats the message with args.
// The formatted message will be shown in the HTTP response while err is kept internally for logging
func Wrapf(err error, code int, message string, args ...any) *HTTPError {
	return &HTTPError{
		inner: err,
		code:  code,
		msg:   fmt.Sprintf(message, args...),
	}
}

// HTTPStatusCode returns associated status code from the err.
// If err is nil, it will return [http.StatusOK].
// If err implements HTTPStatusCoder, it will return associated status code.
// Otherwise, [http.StatusInternalServerError] is returned.
func HTTPStatusCode(err error) int {
	if err == nil {
		return http.StatusOK
	}

	if statuser, ok := err.(interface{ HTTPStatusCode() int }); ok {
		return statuser.HTTPStatusCode()
	}

	return http.StatusInternalServerError
}

func HTTPResponseMessage(err error) (string, bool) {
	if msger, ok := err.(interface{ HTTPResponseMessage() string }); ok {
		msg := msger.HTTPResponseMessage()
		return msg, msg != ""
	}

	return "", false
}

func HTTPErrorData(err error) []response.ErrorData {
	i, ok := err.(interface{ ErrorData() []response.ErrorData })
	if !ok {
		return nil
	}
	return i.ErrorData()
}
