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
	ErrInvalidTaskTitle  = errors.New("title is required")
	ErrInvalidTaskStatus = errors.New("status must be backlog, todo, doing, review or done")
	ErrAssigneeNotFound  = errors.New("assignee not found")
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
	status := input.Status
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
// lists all of them; any other status must be valid.
func (s *TaskService) List(ctx context.Context, ownerID uuid.UUID, status string) ([]*model.Task, error) {
	if status != "" && !model.ValidStatus(status) {
		return nil, ErrInvalidTaskStatus
	}
	return s.tasks.ListByOwner(ctx, ownerID, status)
}

// Update changes only the fields that are set. The task must
// belong to ownerID, or it looks like it does not exist at all.
func (s *TaskService) Update(ctx context.Context, ownerID, id uuid.UUID, input model.UpdateTaskInput) (*model.Task, error) {
	task, err := s.tasks.GetByID(ctx, ownerID, id)
	if err != nil {
		return nil, err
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
		if !model.ValidStatus(*input.Status) {
			return nil, ErrInvalidTaskStatus
		}
		task.Status = *input.Status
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
