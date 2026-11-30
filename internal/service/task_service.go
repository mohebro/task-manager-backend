package service

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
)

var (
	ErrInvalidTaskTitle    = errors.New("title is required")
	ErrInvalidTaskStatus   = errors.New("status must be backlog, todo, doing, review or done")
	ErrAssigneeNotFound    = repository.ErrAssigneeNotFound
	ErrNothingToUpdate     = errors.New("nothing to update")
	ErrConflictingAssignee = errors.New("clear_assignee and assignee_id cannot be set together")
	ErrInvalidPagination   = errors.New("limit must be 1-100 and offset must be 0 or more")
)

// TaskService owns task validation and owner scoping.
// It depends on the TaskRepository and UserRepository interfaces,
// not on Postgres, so it can be tested with fake repositories.
type TaskService struct {
	tasks repository.TaskRepository
	users repository.UserRepository
}

func NewTaskService(tasks repository.TaskRepository, users repository.UserRepository) *TaskService {
	return &TaskService{tasks: tasks, users: users}
}

// Create makes a task owned by ownerID. An empty status defaults
// to backlog. A set assignee must be an existing user.
func (s *TaskService) Create(ctx context.Context, ownerID uuid.UUID, input model.CreateTaskInput) (*model.Task, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return nil, ErrInvalidTaskTitle
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = model.StatusBacklog
	}
	if !model.ValidStatus(status) {
		return nil, ErrInvalidTaskStatus
	}
	if err := s.checkAssignee(ctx, input.AssigneeID); err != nil {
		return nil, err
	}
	return s.tasks.Create(ctx, &model.Task{
		OwnerID:     ownerID,
		AssigneeID:  input.AssigneeID,
		Title:       title,
		Description: strings.TrimSpace(input.Description),
		Status:      status,
	})
}

// Get returns one task, only when it belongs to ownerID.
func (s *TaskService) Get(ctx context.Context, ownerID, id uuid.UUID) (*model.Task, error) {
	return s.tasks.GetByID(ctx, ownerID, id)
}

// List returns the owner's tasks, oldest first. An empty status
// lists all of them; any other status must be valid. Status is
// trimmed like everywhere else, so "?status= todo" works. Limit 0
// means the default page size; a limit over the max or a negative
// offset is a 400.
func (s *TaskService) List(ctx context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error) {
	opts.Status = strings.TrimSpace(opts.Status)
	if opts.Status != "" && !model.ValidStatus(opts.Status) {
		return nil, ErrInvalidTaskStatus
	}
	if opts.Limit == 0 {
		opts.Limit = model.DefaultListLimit
	}
	if opts.Limit < 0 || opts.Limit > model.MaxListLimit || opts.Offset < 0 {
		return nil, ErrInvalidPagination
	}
	return s.tasks.ListByOwner(ctx, ownerID, opts)
}

// Update changes only the fields that are set. The task must
// belong to ownerID, or it looks like it does not exist at all.
func (s *TaskService) Update(ctx context.Context, ownerID, id uuid.UUID, input model.UpdateTaskInput) (*model.Task, error) {
	task, err := s.tasks.GetByID(ctx, ownerID, id)
	if err != nil {
		return nil, err
	}
	// clear_assignee and assignee_id together are ambiguous: the
	// old code silently let clear win, so refuse them instead.
	if input.ClearAssignee && input.AssigneeID != nil {
		return nil, ErrConflictingAssignee
	}
	// An empty body changes nothing, so it must not touch the
	// database or bump updated_at.
	if input.Title == nil && input.Description == nil && input.Status == nil &&
		input.AssigneeID == nil && !input.ClearAssignee {
		return nil, ErrNothingToUpdate
	}
	if input.Title != nil {
		title := strings.TrimSpace(*input.Title)
		if title == "" {
			return nil, ErrInvalidTaskTitle
		}
		task.Title = title
	}
	if input.Description != nil {
		task.Description = strings.TrimSpace(*input.Description)
	}
	if input.Status != nil {
		status := strings.TrimSpace(*input.Status)
		if !model.ValidStatus(status) {
			return nil, ErrInvalidTaskStatus
		}
		task.Status = status
	}
	if input.ClearAssignee {
		task.AssigneeID = nil
	} else if input.AssigneeID != nil {
		if err := s.checkAssignee(ctx, input.AssigneeID); err != nil {
			return nil, err
		}
		task.AssigneeID = input.AssigneeID
	}
	return s.tasks.Update(ctx, task)
}

// Delete removes a task owned by ownerID.
func (s *TaskService) Delete(ctx context.Context, ownerID, id uuid.UUID) error {
	if _, err := s.tasks.GetByID(ctx, ownerID, id); err != nil {
		return err
	}
	return s.tasks.Delete(ctx, ownerID, id)
}

// checkAssignee does nothing for a nil assignee; otherwise the
// assignee must be an existing user.
func (s *TaskService) checkAssignee(ctx context.Context, assigneeID *uuid.UUID) error {
	if assigneeID == nil {
		return nil
	}
	if _, err := s.users.GetByID(ctx, *assigneeID); err != nil {
		if errors.Is(err, repository.ErrUserNotFound) {
			return ErrAssigneeNotFound
		}
		return err
	}
	return nil
}
