package handler

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/raf555/scraper/pkg/http/httperr"
	"github.com/raf555/scraper/pkg/http/server/response"
	"github.com/raf555/salome/melt/log"

	"github.com/gin-gonic/gin"
)

type Handler[req, res any] = func(context.Context, *req) (*res, error)

// MakeHandler wraps http controller with request binder and sends response accordingly.
//
// handler can return a http error from [httperr] package to specify status code for the response.
//
// error handling for requestBinder is the same as handler.
//
// Both implementation of handler is encouraged to use [httperr.Wrapf] to wrap the error to make the best result.
// Otherwise, this handler will always return 5xx error.
func MakeHandler[reqT, resT any](
	handler Handler[reqT, resT],
	requestBinder RequestBinder[reqT],
	opts ...HandlerOption,
) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		wrappedCtx := &ginCtx{ctx}

		req, err := requestBinder(wrappedCtx)
		if err != nil {
			sendResponse(wrappedCtx, (*resT)(nil), err)
			return
		}

		res, err := handler(wrappedCtx, req)
		sendResponse(wrappedCtx, res, err, opts...)
	}
}

type SimpleHandler[res any] = func(context.Context) (*res, error)

func MakeSimpleHandler[res any](handler SimpleHandler[res]) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		wrappedCtx := &ginCtx{ctx}
		res, err := handler(wrappedCtx)
		sendResponse(wrappedCtx, res, err)
	}
}

func sendResponse[resT any](ctx *ginCtx, res *resT, err error, opts ...HandlerOption) {
	options := resolveOptions(ctx.Context, opts...)

	statusCode := httperr.HTTPStatusCode(err)
	statusCodeMessage := http.StatusText(statusCode)

	if err != nil {
		l := log.FromContext(ctx)
		logFn := l.ErrorContext
		if statusCode >= 400 && statusCode < 500 {
			logFn = l.WarnContext
		}
		logFn(ctx, "HTTP error occurred", log.Error(err), slog.Int("code", statusCode))

		innerErrMsg := statusCodeMessage

		errMsg, ok := httperr.HTTPResponseMessage(err)
		if ok {
			innerErrMsg = errMsg
		}

		errData := httperr.HTTPErrorData(err)

		ctx.JSON(statusCode, &response.ResponseT[*resT]{
			Message:   innerErrMsg,
			ErrorData: errData,
		})
		return
	}

	httpRes := &response.ResponseT[*resT]{
		Message: statusCodeMessage,
		Data:    res,
	}

	// override if present in res
	if res != nil {
		if code, ok := response.HasHTTPStatusCode(res); ok {
			statusCode = code
		}
		if msg, ok := response.HasHTTPResponseMessage(res); ok {
			httpRes.Message = msg
		}
	}

	if res != nil && options.asIs {
		ctx.JSON(statusCode, res)
		return
	}

	ctx.JSON(statusCode, httpRes)
}

type (
	RedirectResult struct {
		Code  int
		Path  string
		Query url.Values
	}

	// RedirectHandler is a simple HTTP request handler which accepts request and redirects into given path.
	RedirectHandler[req any] = func(context.Context, *req) (RedirectResult, error)

	// SimpleRedirectHandler is a simple HTTP request handler which redirects into given path.
	SimpleRedirectHandler = func(context.Context) (RedirectResult, error)
)

func MakeRedirectHandler[reqT any](
	handler RedirectHandler[reqT],
	requestBinder RequestBinder[reqT],
) gin.HandlerFunc {
	return func(gCtx *gin.Context) {
		ctx := &ginCtx{gCtx}

		req, err := requestBinder(ctx)
		if err != nil {
			sendResponse(ctx, (*struct{})(nil), err)
			return
		}

		result, err := handler(ctx, req)
		if err != nil {
			sendResponse(ctx, (*struct{})(nil), err)
			return
		}

		code := result.Code
		if code == 0 {
			code = http.StatusTemporaryRedirect
		}

		path := result.Path
		if len(result.Query) > 0 {
			path += "?" + result.Query.Encode()
		}
		gCtx.Redirect(code, path)
	}
}

func MakeSimpleRedirectHandler(handler SimpleRedirectHandler) gin.HandlerFunc {
	return MakeRedirectHandler(
		func(ctx context.Context, _ *struct{}) (RedirectResult, error) {
			return handler(ctx)
		},
		NoopRequestBinder,
	)
}
