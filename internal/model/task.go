package model

import (
	"time"

	"github.com/google/uuid"
)

// Task statuses, in the order a task moves through them.
// They follow the Hamdast task model.
const (
	StatusBacklog = "backlog"
	StatusTodo    = "todo"
	StatusDoing   = "doing"
	StatusReview  = "review"
	StatusDone    = "done"
)

// ValidStatus reports whether s is one of the task statuses.
func ValidStatus(s string) bool {
	switch s {
	case StatusBacklog, StatusTodo, StatusDoing, StatusReview, StatusDone:
		return true
	default:
		return false
	}
}

// Task is one item of work. OwnerID is the user who created it;
// every task operation is scoped to the owner. AssigneeID is the
// team member doing the work, or nil when nobody is assigned yet.
type Task struct {
	ID          uuid.UUID  `json:"id"`
	OwnerID     uuid.UUID  `json:"owner_id"`
	AssigneeID  *uuid.UUID `json:"assignee_id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CreateTaskInput is the body of POST /tasks. Status may be left
// empty and defaults to backlog; AssigneeID may be left out.
type CreateTaskInput struct {
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	AssigneeID  *uuid.UUID `json:"assignee_id"`
}

// UpdateTaskInput is the body of PATCH /tasks/:id. Only the fields
// that are set are changed. To remove the assignee, send
// clear_assignee true; sending assignee_id null is the same as
// leaving it out, because JSON null decodes to a nil pointer.
type UpdateTaskInput struct {
	Title         *string    `json:"title"`
	Description   *string    `json:"description"`
	Status        *string    `json:"status"`
	AssigneeID    *uuid.UUID `json:"assignee_id"`
	ClearAssignee bool       `json:"clear_assignee"`
}
