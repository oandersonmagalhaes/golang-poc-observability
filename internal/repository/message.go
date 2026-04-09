package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/XSAM/otelsql"
	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/anderfernandes/golang-observability/internal/model"
)

type MessageRepository struct {
	db          *sql.DB
	rdb         *redis.Client
	cacheHits   metric.Int64Counter
	cacheMisses metric.Int64Counter
}

func NewDB(dsn string) (*sql.DB, error) {
	driverName, err := otelsql.Register("pgx",
		otelsql.WithAttributes(semconv.DBSystemPostgreSQL),
	)
	if err != nil {
		return nil, fmt.Errorf("otelsql register: %w", err)
	}

	db, err := sql.Open(driverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("sql open: %w", err)
	}

	if _, err := otelsql.RegisterDBStatsMetrics(db); err != nil {
		return nil, fmt.Errorf("otelsql db stats: %w", err)
	}

	return db, nil
}

func NewRedisClient(addr string) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{Addr: addr})

	if err := redisotel.InstrumentTracing(rdb); err != nil {
		return nil, fmt.Errorf("redisotel tracing: %w", err)
	}
	if err := redisotel.InstrumentMetrics(rdb); err != nil {
		return nil, fmt.Errorf("redisotel metrics: %w", err)
	}

	return rdb, nil
}

func NewMessageRepository(db *sql.DB, rdb *redis.Client) (*MessageRepository, error) {
	meter := otel.Meter("messages-api/repository")

	hits, err := meter.Int64Counter("cache.hits.total",
		metric.WithDescription("Total Redis cache hits"),
	)
	if err != nil {
		return nil, err
	}

	misses, err := meter.Int64Counter("cache.misses.total",
		metric.WithDescription("Total Redis cache misses"),
	)
	if err != nil {
		return nil, err
	}

	return &MessageRepository{
		db:          db,
		rdb:         rdb,
		cacheHits:   hits,
		cacheMisses: misses,
	}, nil
}

func cacheKey(userID string) string {
	return fmt.Sprintf("messages:user:%s", userID)
}

func (r *MessageRepository) Create(ctx context.Context, userID, content string) (*model.Message, error) {
	var msg model.Message
	err := r.db.QueryRowContext(ctx,
		`INSERT INTO messages (user_id, content) VALUES ($1, $2)
		 RETURNING id, user_id, content, created_at, updated_at`,
		userID, content,
	).Scan(&msg.ID, &msg.UserID, &msg.Content, &msg.CreatedAt, &msg.UpdatedAt)
	if err != nil {
		return nil, fmt.Errorf("insert message: %w", err)
	}

	r.rdb.Del(ctx, cacheKey(userID))

	return &msg, nil
}

func (r *MessageRepository) List(ctx context.Context, userID string) ([]*model.Message, error) {
	key := cacheKey(userID)

	cached, err := r.rdb.Get(ctx, key).Bytes()
	if err == nil {
		var msgs []*model.Message
		if jsonErr := json.Unmarshal(cached, &msgs); jsonErr == nil {
			r.cacheHits.Add(ctx, 1, metric.WithAttributes(attribute.String("user.id", userID)))
			return msgs, nil
		}
	}

	r.cacheMisses.Add(ctx, 1, metric.WithAttributes(attribute.String("user.id", userID)))

	rows, err := r.db.QueryContext(ctx,
		`SELECT id, user_id, content, created_at, updated_at
		 FROM messages WHERE user_id = $1
		 ORDER BY created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	defer rows.Close()

	var msgs []*model.Message
	for rows.Next() {
		var msg model.Message
		if err := rows.Scan(&msg.ID, &msg.UserID, &msg.Content, &msg.CreatedAt, &msg.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan message: %w", err)
		}
		msgs = append(msgs, &msg)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows error: %w", err)
	}

	if data, jsonErr := json.Marshal(msgs); jsonErr == nil {
		r.rdb.Set(ctx, key, data, 30*time.Second)
	}

	return msgs, nil
}

func (r *MessageRepository) GetByID(ctx context.Context, id string) (*model.Message, error) {
	var msg model.Message
	err := r.db.QueryRowContext(ctx,
		`SELECT id, user_id, content, created_at, updated_at FROM messages WHERE id = $1`,
		id,
	).Scan(&msg.ID, &msg.UserID, &msg.Content, &msg.CreatedAt, &msg.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get message: %w", err)
	}
	return &msg, nil
}

func (r *MessageRepository) Update(ctx context.Context, id, userID, content string) (*model.Message, error) {
	var msg model.Message
	err := r.db.QueryRowContext(ctx,
		`UPDATE messages SET content = $1, updated_at = NOW()
		 WHERE id = $2 AND user_id = $3
		 RETURNING id, user_id, content, created_at, updated_at`,
		content, id, userID,
	).Scan(&msg.ID, &msg.UserID, &msg.Content, &msg.CreatedAt, &msg.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("update message: %w", err)
	}

	r.rdb.Del(ctx, cacheKey(userID))

	return &msg, nil
}

func (r *MessageRepository) Delete(ctx context.Context, id, userID string) (bool, error) {
	result, err := r.db.ExecContext(ctx,
		`DELETE FROM messages WHERE id = $1 AND user_id = $2`,
		id, userID,
	)
	if err != nil {
		return false, fmt.Errorf("delete message: %w", err)
	}

	rows, _ := result.RowsAffected()
	if rows > 0 {
		r.rdb.Del(ctx, cacheKey(userID))
	}

	return rows > 0, nil
}
