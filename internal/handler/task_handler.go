package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/service"
)

type taskService interface {
	Create(ctx context.Context, ownerID uuid.UUID, input model.CreateTaskInput) (*model.Task, error)
	Get(ctx context.Context, ownerID, id uuid.UUID) (*model.Task, error)
	List(ctx context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error)
	Update(ctx context.Context, ownerID, id uuid.UUID, input model.UpdateTaskInput) (*model.Task, error)
	Delete(ctx context.Context, ownerID, id uuid.UUID) error
}

type TaskHandler struct {
	service taskService
	logger  *slog.Logger
	// dev is true only when APP_ENV=dev. It decides whether a 500
	// returns the exact error to the client. Never log or return
	// passwords or tokens; the error here never contains them.
	dev bool
}

func NewTaskHandler(service taskService, logger *slog.Logger, dev bool) *TaskHandler {
	return &TaskHandler{service: service, logger: logger, dev: dev}
}

func (h *TaskHandler) taskOwnerID(c *gin.Context) (uuid.UUID, bool) {
	ownerID, ok := UserIDFromContext(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return uuid.Nil, false
	}
	return ownerID, true
}

func (h *TaskHandler) taskID(c *gin.Context) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid task id"})
		return uuid.Nil, false
	}
	return id, true
}

// CreateTask creates a task owned by the caller.
// 201 on success, 400 on invalid input or unknown assignee.
//
// @Summary Create a task
// @Description Creates a task owned by the caller. Status defaults to backlog.
// @Tags tasks
// @Accept json
// @Produce json
// @Param input body model.CreateTaskInput true "Task details"
// @Success 201 {object} model.Task
// @Failure 400 {object} handler.ErrorResponse
// @Failure 401 {object} handler.ErrorResponse
// @Security BearerAuth
// @Router /tasks [post]
func (h *TaskHandler) CreateTask(c *gin.Context) {
	ownerID, ok := h.taskOwnerID(c)
	if !ok {
		return
	}
	var input model.CreateTaskInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	task, err := h.service.Create(c.Request.Context(), ownerID, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, task)
}

// parseListOptions reads ?status=, ?limit= and ?offset= the way
// GET /tasks does. It returns an error on a bad value instead of
// answering itself, so the JSON handler and the web list page share
// one parser and each renders the error in its own format.
func parseListOptions(c *gin.Context) (model.ListOptions, error) {
	opts := model.ListOptions{Status: c.Query("status")}
	if raw := c.Query("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			return opts, errors.New("invalid limit")
		}
		opts.Limit = limit
	}
	if raw := c.Query("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil {
			return opts, errors.New("invalid offset")
		}
		opts.Offset = offset
	}
	return opts, nil
}

// ListTasks returns the caller's tasks, oldest first.
// ?status= filters by one status; an invalid status is a 400.
// ?limit= caps the page (1-100, default 50) and ?offset= skips
// rows (default 0); a non-numeric or out-of-range value is a 400.
//
// @Summary List my tasks
// @Description Returns the caller's tasks, oldest first. Optional status filter and pagination.
// @Tags tasks
// @Produce json
// @Param status query string false "Status filter" Enums(backlog, todo, doing, review, done)
// @Param limit query int false "Page size, 1-100 (default 50)"
// @Param offset query int false "Rows to skip (default 0)"
// @Success 200 {array} model.Task
// @Failure 400 {object} handler.ErrorResponse
// @Failure 401 {object} handler.ErrorResponse
// @Security BearerAuth
// @Router /tasks [get]
func (h *TaskHandler) ListTasks(c *gin.Context) {
	ownerID, ok := h.taskOwnerID(c)
	if !ok {
		return
	}
	opts, err := parseListOptions(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tasks, err := h.service.List(c.Request.Context(), ownerID, opts)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, tasks)
}

// GetTask returns one task of the caller.
//
// @Summary Get a task
// @Description Returns one task owned by the caller.
// @Tags tasks
// @Produce json
// @Param id path string true "Task id"
// @Success 200 {object} model.Task
// @Failure 400 {object} handler.ErrorResponse
// @Failure 401 {object} handler.ErrorResponse
// @Failure 404 {object} handler.ErrorResponse
// @Security BearerAuth
// @Router /tasks/{id} [get]
func (h *TaskHandler) GetTask(c *gin.Context) {
	ownerID, ok := h.taskOwnerID(c)
	if !ok {
		return
	}
	id, ok := h.taskID(c)
	if !ok {
		return
	}
	task, err := h.service.Get(c.Request.Context(), ownerID, id)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, task)
}

// UpdateTask changes only the fields that are set in the body.
// An empty body is a 400, and clear_assignee together with
// assignee_id is a 400.
//
// @Summary Update a task
// @Description Changes only the fields set in the body. Send clear_assignee true to remove the assignee.
// @Tags tasks
// @Accept json
// @Produce json
// @Param id path string true "Task id"
// @Param input body model.UpdateTaskInput true "Fields to change"
// @Success 200 {object} model.Task
// @Failure 400 {object} handler.ErrorResponse
// @Failure 401 {object} handler.ErrorResponse
// @Failure 404 {object} handler.ErrorResponse
// @Security BearerAuth
// @Router /tasks/{id} [patch]
func (h *TaskHandler) UpdateTask(c *gin.Context) {
	ownerID, ok := h.taskOwnerID(c)
	if !ok {
		return
	}
	id, ok := h.taskID(c)
	if !ok {
		return
	}
	var input model.UpdateTaskInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	task, err := h.service.Update(c.Request.Context(), ownerID, id, input)
	if err != nil {
		h.writeError(c, err)
		return
	}
	c.JSON(http.StatusOK, task)
}

// DeleteTask removes one task of the caller. 204, no body.
//
// @Summary Delete a task
// @Description Removes one task owned by the caller.
// @Tags tasks
// @Param id path string true "Task id"
// @Success 204 "No content"
// @Failure 400 {object} handler.ErrorResponse
// @Failure 401 {object} handler.ErrorResponse
// @Failure 404 {object} handler.ErrorResponse
// @Security BearerAuth
// @Router /tasks/{id} [delete]
func (h *TaskHandler) DeleteTask(c *gin.Context) {
	ownerID, ok := h.taskOwnerID(c)
	if !ok {
		return
	}
	id, ok := h.taskID(c)
	if !ok {
		return
	}
	if err := h.service.Delete(c.Request.Context(), ownerID, id); err != nil {
		h.writeError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *TaskHandler) writeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, repository.ErrTaskNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "task not found"})
	case errors.Is(err, service.ErrInvalidTaskTitle),
		errors.Is(err, service.ErrInvalidTaskStatus),
		errors.Is(err, service.ErrAssigneeNotFound),
		errors.Is(err, service.ErrNothingToUpdate),
		errors.Is(err, service.ErrConflictingAssignee),
		errors.Is(err, service.ErrInvalidPagination):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
	default:
		// The exact error is always logged server-side with the
		// request id, so a later failure can be traced. The client
		// only sees the detail in dev; in production it gets a
		// generic message and the request id to report.
		requestID, _ := RequestIDFromContext(c)
		h.logger.Error("internal error",
			"request_id", requestID,
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"error", err.Error(),
		)
		if h.dev {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "request_id": requestID})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error", "request_id": requestID})
	}
}
