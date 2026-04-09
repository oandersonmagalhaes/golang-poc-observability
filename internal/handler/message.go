package handler

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/anderfernandes/golang-observability/internal/middleware"
	"github.com/anderfernandes/golang-observability/internal/model"
	"github.com/anderfernandes/golang-observability/internal/service"
)

type MessageHandler struct {
	service *service.MessageService
}

func NewMessageHandler(svc *service.MessageService) *MessageHandler {
	return &MessageHandler{service: svc}
}

func (h *MessageHandler) RegisterRoutes(r chi.Router) {
	r.Post("/messages", h.Create)
	r.Get("/messages", h.List)
	r.Get("/messages/{id}", h.GetByID)
	r.Put("/messages/{id}", h.Update)
	r.Delete("/messages/{id}", h.Delete)
}

func (h *MessageHandler) Create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req model.CreateMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Content == "" {
		jsonError(w, "content is required", http.StatusBadRequest)
		return
	}

	msg, err := h.service.Create(ctx, user.UserID, req.Content)
	if err != nil {
		middleware.LoggerFromContext(ctx).ErrorContext(ctx, "create message failed", slog.String("error", err.Error()))
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}

	jsonResponse(w, http.StatusCreated, msg)
}

func (h *MessageHandler) List(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	msgs, err := h.service.List(ctx, user.UserID)
	if err != nil {
		middleware.LoggerFromContext(ctx).ErrorContext(ctx, "list messages failed", slog.String("error", err.Error()))
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}

	if msgs == nil {
		msgs = []*model.Message{}
	}

	jsonResponse(w, http.StatusOK, msgs)
}

func (h *MessageHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	id := chi.URLParam(r, "id")

	msg, err := h.service.GetByID(ctx, id, user.UserID)
	if err != nil {
		middleware.LoggerFromContext(ctx).ErrorContext(ctx, "get message failed", slog.String("error", err.Error()))
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if msg == nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}

	jsonResponse(w, http.StatusOK, msg)
}

func (h *MessageHandler) Update(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	id := chi.URLParam(r, "id")

	var req model.UpdateMessageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Content == "" {
		jsonError(w, "content is required", http.StatusBadRequest)
		return
	}

	msg, err := h.service.Update(ctx, id, user.UserID, req.Content)
	if err != nil {
		middleware.LoggerFromContext(ctx).ErrorContext(ctx, "update message failed", slog.String("error", err.Error()))
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if msg == nil {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}

	jsonResponse(w, http.StatusOK, msg)
}

func (h *MessageHandler) Delete(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, ok := middleware.UserFromContext(ctx)
	if !ok {
		jsonError(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	id := chi.URLParam(r, "id")

	deleted, err := h.service.Delete(ctx, id, user.UserID)
	if err != nil {
		middleware.LoggerFromContext(ctx).ErrorContext(ctx, "delete message failed", slog.String("error", err.Error()))
		jsonError(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if !deleted {
		jsonError(w, "not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func jsonResponse(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func jsonError(w http.ResponseWriter, msg string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
