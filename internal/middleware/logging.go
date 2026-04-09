package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		start := time.Now()

		// Wrap ResponseWriter to capture status code
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		// Log incoming request (span already exists in ctx via otelhttp)
		slog.InfoContext(ctx, "incoming request",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.String("remote_addr", r.RemoteAddr),
		)

		next.ServeHTTP(ww, r)

		// After handler: attach chi route pattern to otelhttp metric labels
		if labeler, ok := otelhttp.LabelerFromContext(ctx); ok {
			labeler.Add(semconv.HTTPRoute(r.URL.Path))
		}

		logger := LoggerFromContext(r.Context())
		logger.InfoContext(r.Context(), "request completed",
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status_code", ww.Status()),
			slog.Int64("latency_ms", time.Since(start).Milliseconds()),
			slog.Int("bytes_written", ww.BytesWritten()),
		)
	})
}
