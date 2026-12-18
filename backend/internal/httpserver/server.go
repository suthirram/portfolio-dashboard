// Package httpserver wires HTTP routes, middleware, and graceful shutdown.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"
	"go.mongodb.org/mongo-driver/mongo"
	"go.opentelemetry.io/contrib/instrumentation/github.com/labstack/echo/otelecho"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"portfolio-dashboard/api"
	"portfolio-dashboard/internal/config"
	"portfolio-dashboard/internal/controllers"
	"portfolio-dashboard/internal/logging"
	"portfolio-dashboard/internal/persistence"
)

// New builds an *echo.Echo with routes and middleware wired up.
func New(cfg config.Config, logger *zap.Logger, db *mongo.Database, h *controllers.Controller) *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	stdLogger, _ := zap.NewStdLogAt(logger, zapcore.ErrorLevel)
	e.StdLogger = stdLogger
	e.HTTPErrorHandler = errorHandler(logger)

	e.Server.ReadTimeout = cfg.ReadTimeout
	e.Server.WriteTimeout = cfg.WriteTimeout
	e.Server.IdleTimeout = cfg.IdleTimeout

	e.Use(middleware.RequestID())
	e.Use(otelecho.Middleware(cfg.OTelServiceName, otelecho.WithSkipper(func(c echo.Context) bool {
		return c.Path() == "/api/healthz"
	})))
	e.Use(RequestLogger(logger))
	e.Use(middleware.Recover())
	e.Use(middleware.ContextTimeoutWithConfig(middleware.ContextTimeoutConfig{
		Timeout: cfg.RequestTimeout,
	}))
	// Credentialed CORS forbids the "*" wildcard, so the fallback is the
	// local dev origins; production must set CORS_ALLOWED_ORIGINS
	// explicitly (DD-001 §5.1).
	origins := cfg.CORSAllowedOrigins
	if len(origins) == 0 {
		origins = []string{"http://localhost:3000", "http://localhost:5173"}
	}
	e.Use(middleware.CORSWithConfig(middleware.CORSConfig{
		AllowOrigins:     origins,
		AllowCredentials: true,
		AllowMethods:     []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions},
		AllowHeaders:     []string{echo.HeaderAccept, echo.HeaderAuthorization, echo.HeaderContentType, "If-None-Match", "X-CSRF-Token", "X-Requested-With"},
		// A cross-origin client can only read ETag (the logo map's 304
		// revalidation) when it is exposed.
		ExposeHeaders: []string{"ETag"},
		MaxAge:        300,
	}))
	e.Use(CSRFCheck())
	e.Use(LogoBodyLimit())
	e.Use(AuthGate(persistence.New(db), logger, cfg.CookieSecure))

	e.GET("/api/healthz", healthHandler(db))
	// openapi.yaml is split by domain under api/specs/. The root file
	// $refs the per-domain path files (under api/specs/<domain>/) plus
	// portfolio-api.yaml (component surface). Serve each one at its
	// path-preserving URL so a browser loading the live spec can
	// follow the relative refs.
	for _, rel := range []string{
		"openapi.yaml", "portfolio-api.yaml",
		"holdings/holdings.yaml", "market/market.yaml",
		"auth/auth.yaml", "admin/admin.yaml",
		"history/history.yaml", "gold/gold.yaml",
		"recap/recap.yaml", "logos/logos.yaml",
	} {
		e.File("/api/specs/"+rel, "api/specs/"+rel)
	}

	// Stash the echo.Context on the request context so cookie-issuing
	// handlers (signup/login/logout) can write Set-Cookie headers.
	stashEcho := func(f api.StrictHandlerFunc, _ string) api.StrictHandlerFunc {
		return func(c echo.Context, req any) (any, error) {
			c.SetRequest(c.Request().WithContext(controllers.WithEchoContext(c.Request().Context(), c)))
			return f(c, req)
		}
	}
	// Gold routes need Postgres; when it is not attached every /api/gold/*
	// operation degrades to 503 here, once, instead of a nil-guard in each
	// handler (DD-003 §1). The error handler renders the OpenAPI shape.
	goldGate := func(f api.StrictHandlerFunc, _ string) api.StrictHandlerFunc {
		return func(c echo.Context, req any) (any, error) {
			if isGoldRoute(c.Path()) && !h.GoldAvailable() {
				return nil, echo.NewHTTPError(http.StatusServiceUnavailable, "gold storage unavailable")
			}
			return f(c, req)
		}
	}
	strict := api.NewStrictHandler(h, []api.StrictMiddlewareFunc{stashEcho, goldGate})
	api.RegisterHandlersWithBaseURL(e, strict, "/api")

	return e
}

// Run starts e and blocks until ctx is cancelled or the server fails.
// On ctx cancellation it performs a graceful shutdown bounded by cfg.ShutdownTimeout.
func Run(ctx context.Context, e *echo.Echo, cfg config.Config, logger *zap.Logger) error {
	errCh := make(chan error, 1)
	go func() {
		addr := ":" + cfg.Port
		logger.Info("http server listening", zap.String("addr", addr))
		if err := e.Start(addr); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		logger.Info("shutdown signal received, draining connections",
			zap.Duration("timeout", cfg.ShutdownTimeout))
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		if err := e.Shutdown(shutdownCtx); err != nil {
			if listenErr := <-errCh; listenErr != nil {
				logger.Error("listener error during shutdown", zap.String("error", listenErr.Error()))
			}
			return err
		}
		return <-errCh
	}
}

// errorHandler renders errors in the OpenAPI Error shape ({"error": "..."})
// so non-strict routes match the contract used by generated controllers.
func errorHandler(base *zap.Logger) echo.HTTPErrorHandler {
	return func(err error, c echo.Context) {
		if c.Response().Committed {
			return
		}

		ctx := c.Request().Context()
		log := base
		if l, ok := logging.FromContext(ctx); ok {
			log = l
		}

		status := http.StatusInternalServerError
		message := http.StatusText(status)

		if httpErr, ok := errors.AsType[*echo.HTTPError](err); ok {
			status = httpErr.Code
			switch m := httpErr.Message.(type) {
			case nil:
				// keep default StatusText
			case string:
				if m != "" {
					message = m
				}
			default:
				message = fmt.Sprintf("%v", m)
			}
			if httpErr.Internal != nil {
				if ce := log.Check(levelForStatus(status), "http error with internal cause"); ce != nil {
					ce.Write(
						zap.Int("status", status),
						zap.String("path", c.Request().URL.Path),
						zap.String("message", message),
						zap.String("internal", httpErr.Internal.Error()),
					)
				}
			}
		} else {
			log.Error("unhandled error",
				zap.String("path", c.Request().URL.Path),
				zap.String("error", err.Error()),
			)
		}

		if writeErr := c.JSON(status, map[string]string{"error": message}); writeErr != nil {
			log.Error("failed writing error response",
				zap.String("error", writeErr.Error()),
			)
		}
	}
}

func healthHandler(db *mongo.Database) echo.HandlerFunc {
	return func(c echo.Context) error {
		ctx, cancel := context.WithTimeout(c.Request().Context(), 2*time.Second)
		defer cancel()
		if err := db.Client().Ping(ctx, nil); err != nil {
			return c.JSON(http.StatusServiceUnavailable, map[string]string{
				"status": "unhealthy",
				"error":  err.Error(),
			})
		}
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	}
}
