package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
)

// fakeTaskRepo is an in-memory TaskRepository for service tests:
// owner-scoped, no database needed to test validation and scoping.
// lastListOpts records the options the last List call passed, so
// tests can prove the service defaults and trims them.
type fakeTaskRepo struct {
	byOwner      map[uuid.UUID]map[uuid.UUID]*model.Task
	lastListOpts model.ListOptions
}

func newFakeTaskRepo() *fakeTaskRepo {
	return &fakeTaskRepo{byOwner: map[uuid.UUID]map[uuid.UUID]*model.Task{}}
}

func (f *fakeTaskRepo) Create(_ context.Context, task *model.Task) (*model.Task, error) {
	task.ID = uuid.New()
	task.CreatedAt = time.Now()
	task.UpdatedAt = time.Now()
	if f.byOwner[task.OwnerID] == nil {
		f.byOwner[task.OwnerID] = map[uuid.UUID]*model.Task{}
	}
	f.byOwner[task.OwnerID][task.ID] = task
	return task, nil
}

func (f *fakeTaskRepo) GetByID(_ context.Context, ownerID, id uuid.UUID) (*model.Task, error) {
	task, ok := f.byOwner[ownerID][id]
	if !ok {
		return nil, repository.ErrTaskNotFound
	}
	return task, nil
}

func (f *fakeTaskRepo) ListByOwner(_ context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error) {
	f.lastListOpts = opts
	tasks := make([]*model.Task, 0)
	for _, task := range f.byOwner[ownerID] {
		if opts.Status == "" || task.Status == opts.Status {
			tasks = append(tasks, task)
		}
	}
	return tasks, nil
}

func (f *fakeTaskRepo) Update(_ context.Context, task *model.Task) (*model.Task, error) {
	if _, ok := f.byOwner[task.OwnerID][task.ID]; !ok {
		return nil, repository.ErrTaskNotFound
	}
	task.UpdatedAt = time.Now()
	f.byOwner[task.OwnerID][task.ID] = task
	return task, nil
}

func (f *fakeTaskRepo) Delete(_ context.Context, ownerID, id uuid.UUID) error {
	if _, ok := f.byOwner[ownerID][id]; !ok {
		return repository.ErrTaskNotFound
	}
	delete(f.byOwner[ownerID], id)
	return nil
}

func testTaskService(t *testing.T) (*TaskService, *fakeTaskRepo, *fakeUserRepo, uuid.UUID, uuid.UUID) {
	t.Helper()
	users := newFakeUserRepo()
	owner := &model.User{Name: "Mohsen", Email: "mohsen@example.com", PasswordHash: "x"}
	assignee := &model.User{Name: "Sara", Email: "sara@example.com", PasswordHash: "x"}
	ctx := context.Background()
	if _, err := users.Create(ctx, owner); err != nil {
		t.Fatalf("create owner: %v", err)
	}
	if _, err := users.Create(ctx, assignee); err != nil {
		t.Fatalf("create assignee: %v", err)
	}
	tasks := newFakeTaskRepo()
	return NewTaskService(tasks, users), tasks, users, owner.ID, assignee.ID
}

func TestTaskCreate(t *testing.T) {
	svc, _, _, ownerID, assigneeID := testTaskService(t)
	ctx := context.Background()

	task, err := svc.Create(ctx, ownerID, model.CreateTaskInput{Title: "  Write the API  ", Description: "first task"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if task.Title != "Write the API" {
		t.Fatalf("title = %q, want trimmed", task.Title)
	}
	if task.Status != model.StatusBacklog {
		t.Fatalf("status = %q, want backlog by default", task.Status)
	}
	if task.OwnerID != ownerID {
		t.Fatalf("owner = %v, want %v", task.OwnerID, ownerID)
	}
	if task.AssigneeID != nil {
		t.Fatalf("assignee should be nil, got %v", task.AssigneeID)
	}

	withAssignee, err := svc.Create(ctx, ownerID, model.CreateTaskInput{
		Title: "Review it", Status: model.StatusTodo, AssigneeID: &assigneeID,
	})
	if err != nil {
		t.Fatalf("create with assignee: %v", err)
	}
	if withAssignee.Status != model.StatusTodo || *withAssignee.AssigneeID != assigneeID {
		t.Fatalf("create with assignee: got %+v", withAssignee)
	}

	// A status with spaces is trimmed, like the title is.
	spaced, err := svc.Create(ctx, ownerID, model.CreateTaskInput{Title: "Spaced status", Status: " todo "})
	if err != nil {
		t.Fatalf("create with spaced status: %v", err)
	}
	if spaced.Status != model.StatusTodo {
		t.Fatalf("status = %q, want todo (trimmed)", spaced.Status)
	}

	cases := []struct {
		name  string
		input model.CreateTaskInput
		want  error
	}{
		{"empty title", model.CreateTaskInput{Title: "   "}, ErrInvalidTaskTitle},
		{"bad status", model.CreateTaskInput{Title: "x", Status: "blocked"}, ErrInvalidTaskStatus},
		{"unknown assignee", model.CreateTaskInput{Title: "x", AssigneeID: ptrUUID(uuid.New())}, ErrAssigneeNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.Create(ctx, ownerID, tc.input); !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func ptrUUID(id uuid.UUID) *uuid.UUID { return &id }

func TestTaskGetListUpdateDelete(t *testing.T) {
	svc, _, _, ownerID, assigneeID := testTaskService(t)
	ctx := context.Background()
	otherID := uuid.New()

	one, err := svc.Create(ctx, ownerID, model.CreateTaskInput{Title: "One"})
	if err != nil {
		t.Fatalf("create one: %v", err)
	}
	if _, err := svc.Create(ctx, ownerID, model.CreateTaskInput{Title: "Two", Status: model.StatusDoing}); err != nil {
		t.Fatalf("create two: %v", err)
	}

	// Another owner's task looks like it does not exist.
	if _, err := svc.Get(ctx, otherID, one.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("get as other owner: got %v, want ErrTaskNotFound", err)
	}
	if _, err := svc.Get(ctx, ownerID, uuid.New()); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("get unknown: got %v, want ErrTaskNotFound", err)
	}

	all, err := svc.List(ctx, ownerID, model.ListOptions{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list all: got %d, err %v", len(all), err)
	}
	doing, err := svc.List(ctx, ownerID, model.ListOptions{Status: model.StatusDoing})
	if err != nil || len(doing) != 1 || doing[0].Title != "Two" {
		t.Fatalf("list doing: got %d, err %v", len(doing), err)
	}
	if _, err := svc.List(ctx, ownerID, model.ListOptions{Status: "blocked"}); !errors.Is(err, ErrInvalidTaskStatus) {
		t.Fatalf("list bad status: got %v, want ErrInvalidTaskStatus", err)
	}

	title := "One, renamed"
	status := model.StatusReview
	updated, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{
		Title: &title, Status: &status, AssigneeID: &assigneeID,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != title || updated.Status != status || *updated.AssigneeID != assigneeID {
		t.Fatalf("update: got %+v", updated)
	}

	cleared, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{ClearAssignee: true})
	if err != nil {
		t.Fatalf("clear assignee: %v", err)
	}
	if cleared.AssigneeID != nil {
		t.Fatalf("assignee should be nil after clear, got %v", cleared.AssigneeID)
	}

	badStatus := "blocked"
	if _, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{Status: &badStatus}); !errors.Is(err, ErrInvalidTaskStatus) {
		t.Fatalf("update bad status: got %v, want ErrInvalidTaskStatus", err)
	}
	ghost := uuid.New()
	if _, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{AssigneeID: &ghost}); !errors.Is(err, ErrAssigneeNotFound) {
		t.Fatalf("update unknown assignee: got %v, want ErrAssigneeNotFound", err)
	}
	if _, err := svc.Update(ctx, otherID, one.ID, model.UpdateTaskInput{Title: &title}); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("update as other owner: got %v, want ErrTaskNotFound", err)
	}

	if err := svc.Delete(ctx, otherID, one.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("delete as other owner: got %v, want ErrTaskNotFound", err)
	}
	if err := svc.Delete(ctx, ownerID, one.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := svc.Get(ctx, ownerID, one.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("get after delete: got %v, want ErrTaskNotFound", err)
	}
}

func TestTaskUpdateValidation(t *testing.T) {
	svc, _, _, ownerID, assigneeID := testTaskService(t)
	ctx := context.Background()

	one, err := svc.Create(ctx, ownerID, model.CreateTaskInput{Title: "One"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	// clear_assignee together with assignee_id is ambiguous: 400,
	// not a silent win for clear.
	if _, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{
		ClearAssignee: true, AssigneeID: &assigneeID,
	}); !errors.Is(err, ErrConflictingAssignee) {
		t.Fatalf("clear + assignee: got %v, want ErrConflictingAssignee", err)
	}

	// An empty body changes nothing and must not reach the repo.
	if _, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{}); !errors.Is(err, ErrNothingToUpdate) {
		t.Fatalf("empty update: got %v, want ErrNothingToUpdate", err)
	}

	// A status with spaces is trimmed, like the title is.
	spaced := " doing "
	updated, err := svc.Update(ctx, ownerID, one.ID, model.UpdateTaskInput{Status: &spaced})
	if err != nil {
		t.Fatalf("update with spaced status: %v", err)
	}
	if updated.Status != model.StatusDoing {
		t.Fatalf("status = %q, want doing (trimmed)", updated.Status)
	}
}

func TestTaskListPagination(t *testing.T) {
	svc, tasks, _, ownerID, _ := testTaskService(t)
	ctx := context.Background()

	// No limit asked: the default page size goes to the repo.
	if _, err := svc.List(ctx, ownerID, model.ListOptions{}); err != nil {
		t.Fatalf("list default: %v", err)
	}
	if tasks.lastListOpts.Limit != model.DefaultListLimit {
		t.Fatalf("limit = %d, want default %d", tasks.lastListOpts.Limit, model.DefaultListLimit)
	}

	// A status with spaces is trimmed before it reaches the repo.
	if _, err := svc.List(ctx, ownerID, model.ListOptions{Status: " todo "}); err != nil {
		t.Fatalf("list spaced status: %v", err)
	}
	if tasks.lastListOpts.Status != model.StatusTodo {
		t.Fatalf("status = %q, want todo (trimmed)", tasks.lastListOpts.Status)
	}

	cases := []struct {
		name string
		opts model.ListOptions
	}{
		{"limit over max", model.ListOptions{Limit: model.MaxListLimit + 1}},
		{"negative limit", model.ListOptions{Limit: -1}},
		{"negative offset", model.ListOptions{Offset: -1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.List(ctx, ownerID, tc.opts); !errors.Is(err, ErrInvalidPagination) {
				t.Fatalf("got %v, want ErrInvalidPagination", err)
			}
		})
	}
}
