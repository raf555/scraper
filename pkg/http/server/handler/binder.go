package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"

	"github.com/go-playground/locales/en"
	ut "github.com/go-playground/universal-translator"
	"github.com/go-playground/validator/v10"
	en_translations "github.com/go-playground/validator/v10/translations/en"
	"github.com/raf555/scraper/pkg/http/httperr"
	"github.com/raf555/scraper/pkg/http/server/response"
)

type RequestBinder[req any] = func(GinMinimalContext) (*req, error)

var (
	validate           = validator.New()
	validateTranslator = getValidatorTranslator()
)

func init() {
	en_translations.RegisterDefaultTranslations(validate, validateTranslator)
}

func getValidatorTranslator() ut.Translator {
	en := en.New()
	uni := ut.New(en, en)

	validateTranslator, ok := uni.GetTranslator("en")
	if !ok {
		panic(errors.New("validator translator not found"))
	}

	return validateTranslator
}

// DefaultJSONRequestBodyBinder will try to bind from header, query, uri, and json body into reqT.
func DefaultJSONRequestBodyBinder[reqT any](ctx GinMinimalContext) (*reqT, error) {
	var req reqT

	if err := commonBinder(ctx, &req); err != nil {
		return nil, err
	}

	if err := ctx.ShouldBindJSON(&req); err != nil {
		return nil, bindError(err, "body", "failed to bind JSON from request body")
	}

	if err := validateStruct(ctx, &req); err != nil {
		return nil, err
	}

	return &req, nil
}

// DefaultRequestBinder will try to bind from header, query, and uri into reqT.
func DefaultRequestBinder[reqT any](ctx GinMinimalContext) (*reqT, error) {
	var req reqT
	if err := commonBinder(ctx, &req); err != nil {
		return nil, err
	}

	if err := validateStruct(ctx, &req); err != nil {
		return nil, err
	}

	return &req, nil
}

func commonBinder[reqT any](ctx GinMinimalContext, req *reqT) error {
	if err := ctx.ShouldBindHeader(req); err != nil {
		return bindError(err, "header", "failed to bind header from request")
	}

	if err := ctx.ShouldBindQuery(req); err != nil {
		return bindError(err, "query", "failed to bind query from request")
	}

	if err := ctx.ShouldBindUri(req); err != nil {
		return bindError(err, "uri", "failed to bind uri params from request")
	}

	return nil
}

func bindError(err error, key, message string) *httperr.HTTPError {
	var (
		typeErr   *json.UnmarshalTypeError
		syntaxErr *json.SyntaxError
	)

	value := "invalid value"

	switch {
	case errors.As(err, &typeErr):
		if typeErr.Field != "" {
			key = typeErr.Field
		}
		value = "must be " + jsonTypeName(typeErr.Type)
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		value = "malformed JSON"
	case errors.Is(err, io.EOF):
		value = "request body is empty"
	}

	httpErr := httperr.Wrap(err, http.StatusBadRequest, message)
	httpErr.AddErrorData(response.ErrorData{
		Key:   key,
		Value: value,
	})

	return httpErr
}

func jsonTypeName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Bool:
		return "a boolean"
	case reflect.String:
		return "a string"
	case reflect.Slice, reflect.Array:
		return "an array"
	case reflect.Map, reflect.Struct:
		return "an object"
	default:
		return "a valid value"
	}
}

func validateStruct[reqT any](ctx context.Context, req *reqT) error {
	if err := validate.StructCtx(ctx, req); err != nil {
		errs, ok := err.(validator.ValidationErrors)
		if !ok {
			return httperr.Wrap(err, http.StatusBadRequest, "failed to validate request")
		}

		httpErr := httperr.New(http.StatusBadRequest, "validation failed")

		errData := make([]response.ErrorData, len(errs))
		for i, e := range errs {
			errData[i] = response.ErrorData{
				Key:   e.Field(),
				Value: e.Translate(validateTranslator),
			}
		}
		httpErr.AddErrorData(errData...)

		return httpErr
	}
	return nil
}

func NoopRequestBinder[reqT any](ctx GinMinimalContext) (*reqT, error) {
	var zero reqT
	return &zero, nil
}
