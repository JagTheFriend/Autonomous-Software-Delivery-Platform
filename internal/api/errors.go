package api

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/labstack/echo/v5"
)

type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type AppError struct {
	Status  int
	Code    string
	Message string
}

func (e *AppError) Error() string {
	return e.Message
}

func newError(status int, code, message string) *AppError {
	return &AppError{Status: status, Code: code, Message: message}
}

func HTTPErrorHandler(logger *slog.Logger) echo.HTTPErrorHandler {
	return func(c *echo.Context, err error) {
		if resp, unwrapErr := echo.UnwrapResponse(c.Response()); unwrapErr == nil && resp.Committed {
			return
		}

		status, code, message := http.StatusInternalServerError, "internal_error", "internal server error"
		var appErr *AppError
		var httpErr *echo.HTTPError
		switch {
		case errors.As(err, &appErr):
			status, code, message = appErr.Status, appErr.Code, appErr.Message
		case errors.As(err, &httpErr):
			status = httpErr.Code
			code = codeForStatus(status)
			message = httpErr.Message
			if message == "" {
				message = http.StatusText(status)
			}
		case echo.StatusCode(err) != 0:
			// Echo v5 routes unimplemented paths/methods through sentinel
			// errors that implement HTTPStatusCoder rather than *HTTPError.
			status = echo.StatusCode(err)
			code = codeForStatus(status)
			message = http.StatusText(status)
		}

		if status >= 500 {
			logger.Error("request failed",
				"error", err,
				"status", status,
				"request_id", c.Request().Header.Get(echo.HeaderXRequestID),
			)
		}
		_ = c.JSON(status, ErrorResponse{Error: ErrorBody{Code: code, Message: message}})
	}
}

func codeForStatus(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusMethodNotAllowed:
		return "method_not_allowed"
	case http.StatusConflict:
		return "conflict"
	case http.StatusRequestEntityTooLarge:
		return "payload_too_large"
	case http.StatusUnsupportedMediaType:
		return "unsupported_media_type"
	case http.StatusUnprocessableEntity:
		return "unprocessable_entity"
	case http.StatusTooManyRequests:
		return "too_many_requests"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	default:
		return "internal_error"
	}
}
