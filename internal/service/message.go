package service

import (
	"context"
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/anderfernandes/golang-observability/internal/model"
	"github.com/anderfernandes/golang-observability/internal/repository"
)

type MessageService struct {
	repo            *repository.MessageRepository
	tracer          trace.Tracer
	logger          *slog.Logger
	messagesCreated metric.Int64Counter
}

func NewMessageService(repo *repository.MessageRepository, logger *slog.Logger) (*MessageService, error) {
	meter := otel.Meter("messages-api/service")

	created, err := meter.Int64Counter("messages.created.total",
		metric.WithDescription("Total messages created"),
	)
	if err != nil {
		return nil, fmt.Errorf("create counter: %w", err)
	}

	return &MessageService{
		repo:            repo,
		tracer:          otel.Tracer("messages-api/service"),
		logger:          logger,
		messagesCreated: created,
	}, nil
}

func (s *MessageService) Create(ctx context.Context, userID, content string) (*model.Message, error) {
	ctx, span := s.tracer.Start(ctx, "message.create",
		trace.WithAttributes(attribute.String("user.id", userID)),
	)
	defer span.End()

	msg, err := s.repo.Create(ctx, userID, content)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	span.SetAttributes(attribute.String("message.id", msg.ID))
	s.messagesCreated.Add(ctx, 1, metric.WithAttributes(attribute.String("user.id", userID)))
	s.logger.InfoContext(ctx, "message created",
		slog.String("message_id", msg.ID),
		slog.String("user_id", userID),
	)

	return msg, nil
}

func (s *MessageService) List(ctx context.Context, userID string) ([]*model.Message, error) {
	ctx, span := s.tracer.Start(ctx, "message.list",
		trace.WithAttributes(attribute.String("user.id", userID)),
	)
	defer span.End()

	msgs, err := s.repo.List(ctx, userID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}

	span.SetAttributes(attribute.Int("result.count", len(msgs)))
	s.logger.InfoContext(ctx, "messages listed",
		slog.String("user_id", userID),
		slog.Int("count", len(msgs)),
	)

	return msgs, nil
}

func (s *MessageService) GetByID(ctx context.Context, id, userID string) (*model.Message, error) {
	ctx, span := s.tracer.Start(ctx, "message.get",
		trace.WithAttributes(
			attribute.String("message.id", id),
			attribute.String("user.id", userID),
		),
	)
	defer span.End()

	msg, err := s.repo.GetByID(ctx, id)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	if msg == nil {
		return nil, nil
	}
	// Ensure user can only access their own messages
	if msg.UserID != userID {
		return nil, nil
	}

	return msg, nil
}

func (s *MessageService) Update(ctx context.Context, id, userID, content string) (*model.Message, error) {
	ctx, span := s.tracer.Start(ctx, "message.update",
		trace.WithAttributes(
			attribute.String("message.id", id),
			attribute.String("user.id", userID),
		),
	)
	defer span.End()

	msg, err := s.repo.Update(ctx, id, userID, content)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return nil, err
	}
	if msg != nil {
		s.logger.InfoContext(ctx, "message updated",
			slog.String("message_id", id),
			slog.String("user_id", userID),
		)
	}

	return msg, nil
}

func (s *MessageService) Delete(ctx context.Context, id, userID string) (bool, error) {
	ctx, span := s.tracer.Start(ctx, "message.delete",
		trace.WithAttributes(
			attribute.String("message.id", id),
			attribute.String("user.id", userID),
		),
	)
	defer span.End()

	deleted, err := s.repo.Delete(ctx, id, userID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		return false, err
	}
	if deleted {
		s.logger.InfoContext(ctx, "message deleted",
			slog.String("message_id", id),
			slog.String("user_id", userID),
		)
	}

	return deleted, nil
}
