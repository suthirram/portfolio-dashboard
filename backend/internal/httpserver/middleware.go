package httpserver

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/services"
)

// LogoBodyLimit caps the whole body of PUT /api/logos/{symbol} at
// services.LogoMaxRequestBytes (DD-020 §4). A declared length over the cap is
// refused outright; otherwise the body is wrapped so reading past the cap
// fails, which the handler reports as "image larger than 2 MB". Without it an
// oversized upload would be streamed in full before being rejected.
func LogoBodyLimit() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			request := c.Request()
			if request.Method == http.MethodPut && strings.HasPrefix(request.URL.Path, "/api/logos/") {
				if request.ContentLength > services.LogoMaxRequestBytes {
					return echo.NewHTTPError(http.StatusRequestEntityTooLarge, services.ErrLogoTooLarge.Error())
				}
				request.Body = http.MaxBytesReader(c.Response(), request.Body, services.LogoMaxRequestBytes)
			}
			return next(c)
		}
	}
}

// RequestLogger emits one structured log line per HTTP request and stashes a
// request-scoped logger (carrying request_id) on the request context so
// downstream handlers can correlate their own log lines.
//
// Must be installed AFTER middleware.RequestID so the response header is
// already populated when this middleware reads it.
func RequestLogger(base *zap.Logger) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()

			reqID := c.Response().Header().Get(echo.HeaderXRequestID)
			reqLogger := base.With(zap.String("request_id", reqID))
			if sc := trace.SpanContextFromContext(c.Request().Context()); sc.IsValid() {
				reqLogger = reqLogger.With(
					zap.String("trace_id", sc.TraceID().String()),
					zap.String("span_id", sc.SpanID().String()),
				)
			}
			ctx := logging.IntoContext(c.Request().Context(), reqLogger)
			c.SetRequest(c.Request().WithContext(ctx))

			err := next(c)
			if err != nil {
				c.Error(err)
			}

			req := c.Request()
			res := c.Response()
			if ce := base.Check(levelForStatus(res.Status), "http_request"); ce != nil {
				fields := []zap.Field{
					zap.String("request_id", reqID),
					zap.String("method", req.Method),
					zap.String("path", req.URL.Path),
					zap.String("query", req.URL.RawQuery),
					zap.String("remote", c.RealIP()),
					zap.String("user_agent", req.UserAgent()),
					zap.Int("status", res.Status),
					zap.Int64("bytes", res.Size),
					zap.Duration("duration", time.Since(start)),
				}
				if sc := trace.SpanContextFromContext(req.Context()); sc.IsValid() {
					fields = append(fields,
						zap.String("trace_id", sc.TraceID().String()),
						zap.String("span_id", sc.SpanID().String()),
					)
				}
				ce.Write(fields...)
			}
			return nil
		}
	}
}

func levelForStatus(status int) zapcore.Level {
	switch {
	case status >= 500:
		return zapcore.ErrorLevel
	case status >= 400:
		return zapcore.WarnLevel
	default:
		return zapcore.InfoLevel
	}
}
