package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

type contextKey string

const (
	userContextKey   contextKey = "user"
	loggerContextKey contextKey = "logger"
)

type UserClaims struct {
	UserID string
	Name   string
}

func Auth(secret string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, `{"error":"missing or invalid authorization header"}`, http.StatusUnauthorized)
				return
			}

			tokenStr := strings.TrimPrefix(authHeader, "Bearer ")

			token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
				return []byte(secret), nil
			}, jwt.WithExpirationRequired(), jwt.WithValidMethods([]string{"HS256"}))

			// For fake auth: accept even if expired, only reject malformed tokens
			if err != nil && token == nil {
				http.Error(w, `{"error":"invalid token"}`, http.StatusUnauthorized)
				return
			}

			claims, ok := token.Claims.(jwt.MapClaims)
			if !ok {
				http.Error(w, `{"error":"invalid token claims"}`, http.StatusUnauthorized)
				return
			}

			userID, _ := claims["userId"].(string)
			name, _ := claims["name"].(string)

			if userID == "" {
				http.Error(w, `{"error":"userId missing from token"}`, http.StatusUnauthorized)
				return
			}

			user := &UserClaims{UserID: userID, Name: name}

			// Enrich the active OTEL span with user.id
			span := trace.SpanFromContext(r.Context())
			span.SetAttributes(attribute.String("user.id", userID))

			// Inject user-scoped logger into context
			logger := slog.Default().With(slog.String("user_id", userID))

			ctx := context.WithValue(r.Context(), userContextKey, user)
			ctx = context.WithValue(ctx, loggerContextKey, logger)

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func UserFromContext(ctx context.Context) (*UserClaims, bool) {
	u, ok := ctx.Value(userContextKey).(*UserClaims)
	return u, ok
}

func LoggerFromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerContextKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
