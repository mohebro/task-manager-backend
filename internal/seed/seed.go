// Package seed builds and removes the dev-only test data for Task
// Manager: three fake team members and a handful of tasks between
// them, so the app can be tried out on a fresh database.
//
// Seed data is never a migration: it lives only in this command
// and only runs when APP_ENV=dev. Seed and Unseed both refuse
// in any other environment, so test data can never land in
// production by accident.
package seed

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// ErrNotDev is returned when seed or unseed runs outside dev.
var ErrNotDev = errors.New("seed and unseed only run with APP_ENV=dev")

// Domain is the email domain of every seed user. Unseed finds
// seed users by this domain, so a real user is never touched:
// real accounts do not use test.local.
const Domain = "test.local"

// Password is the (documented, dev-only) password of every seed
// user. It is the same for all three, so trying each login is one
// value to remember.
const Password = "test1234"

type seedUser struct {
	Name  string
	Email string
}

var seedUsers = []seedUser{
	{Name: "Ali", Email: "ali@test.local"},
	{Name: "Sara", Email: "sara@test.local"},
	{Name: "Kian", Email: "kian@test.local"},
}

type seedTask struct {
	Title       string
	Description string
	Status      string
	OwnerEmail  string
	// AssigneeEmail is empty when the task has no assignee yet.
	AssigneeEmail string
}

// Six tasks across the five statuses, with owners and assignees
// spread over the three seed users — including one task with no
// assignee, so the unassigned case is there to try.
var seedTasks = []seedTask{
	{Title: "Set up team repo", Description: "Create the repo and invite the team.", Status: model.StatusDone, OwnerEmail: "ali@test.local", AssigneeEmail: "sara@test.local"},
	{Title: "Write onboarding notes", Description: "Short notes for the next person joining.", Status: model.StatusReview, OwnerEmail: "sara@test.local", AssigneeEmail: "kian@test.local"},
	{Title: "Fix login redirect", Description: "After login the app should land on the task list.", Status: model.StatusDoing, OwnerEmail: "kian@test.local", AssigneeEmail: "ali@test.local"},
	{Title: "Plan sprint 1", Description: "Pick the first week of work.", Status: model.StatusTodo, OwnerEmail: "ali@test.local", AssigneeEmail: "kian@test.local"},
	{Title: "Review task filters", Description: "Check the status filter on the task list.", Status: model.StatusBacklog, OwnerEmail: "sara@test.local", AssigneeEmail: "ali@test.local"},
	{Title: "Update README", Description: "Document the seed command.", Status: model.StatusBacklog, OwnerEmail: "kian@test.local"},
}

// Result counts what Seed did. Skipped means it was already
// there: seeding twice is safe and creates nothing new.
type Result struct {
	UsersCreated int
	UsersSkipped int
	TasksCreated int
	TasksSkipped int
}

// Seed creates the seed users and tasks. Users are made through
// the auth service, so passwords are bcrypt-hashed like any
// registration; tasks go through the task service, so statuses
// and assignees are validated like any task creation.
func Seed(ctx context.Context, users repository.UserRepository, auth *service.AuthService, tasks *service.TaskService, dev bool) (Result, error) {
	var res Result
	if !dev {
		return res, ErrNotDev
	}
	ids := make(map[string]uuid.UUID, len(seedUsers))
	for _, u := range seedUsers {
		existing, err := users.GetByEmail(ctx, u.Email)
		if err == nil {
			ids[u.Email] = existing.ID
			res.UsersSkipped++
			continue
		}
		if !errors.Is(err, repository.ErrUserNotFound) {
			return res, err
		}
		created, _, err := auth.Register(ctx, model.RegisterInput{Name: u.Name, Email: u.Email, Password: Password})
		if err != nil {
			return res, err
		}
		ids[u.Email] = created.ID
		res.UsersCreated++
	}
	// Titles each owner already has, so a second seed run skips
	// instead of duplicating tasks.
	titles := make(map[uuid.UUID]map[string]bool)
	for _, t := range seedTasks {
		ownerID := ids[t.OwnerEmail]
		owned, ok := titles[ownerID]
		if !ok {
			listed, err := tasks.List(ctx, ownerID, model.ListOptions{Limit: model.MaxListLimit})
			if err != nil {
				return res, err
			}
			owned = make(map[string]bool, len(listed))
			for _, task := range listed {
				owned[task.Title] = true
			}
			titles[ownerID] = owned
		}
		if owned[t.Title] {
			res.TasksSkipped++
			continue
		}
		var assigneeID *uuid.UUID
		if t.AssigneeEmail != "" {
			id := ids[t.AssigneeEmail]
			assigneeID = &id
		}
		if _, err := tasks.Create(ctx, ownerID, model.CreateTaskInput{
			Title:       t.Title,
			Description: t.Description,
			Status:      t.Status,
			AssigneeID:  assigneeID,
		}); err != nil {
			return res, err
		}
		owned[t.Title] = true
		res.TasksCreated++
	}
	return res, nil
}

// UnseedResult counts what Unseed removed.
type UnseedResult struct {
	TasksDeleted int
	UsersDeleted int
}

// Unseed removes every @test.local user and every task they own.
// Tasks are deleted first: they reference their owner, and
// deleting the user first would cascade-delete them silently.
// Tasks owned by anyone else are untouched; a task where a seed
// user was only the assignee just loses its assignee
// (assignee_id is ON DELETE SET NULL).
func Unseed(ctx context.Context, users repository.UserRepository, tasks *service.TaskService, dev bool) (UnseedResult, error) {
	var res UnseedResult
	if !dev {
		return res, ErrNotDev
	}
	seeded, err := users.ListByEmailDomain(ctx, Domain)
	if err != nil {
		return res, err
	}
	for _, u := range seeded {
		for {
			listed, err := tasks.List(ctx, u.ID, model.ListOptions{Limit: model.MaxListLimit})
			if err != nil {
				return res, err
			}
			if len(listed) == 0 {
				break
			}
			for _, task := range listed {
				if err := tasks.Delete(ctx, u.ID, task.ID); err != nil {
					return res, err
				}
				res.TasksDeleted++
			}
		}
		if err := users.Delete(ctx, u.ID); err != nil {
			return res, err
		}
		res.UsersDeleted++
	}
	return res, nil
}
