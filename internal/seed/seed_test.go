package seed

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// fakeUserRepo is an in-memory UserRepository for seed tests.
type fakeUserRepo struct {
	byEmail map[string]*model.User
	byID    map[uuid.UUID]*model.User
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{
		byEmail: map[string]*model.User{},
		byID:    map[uuid.UUID]*model.User{},
	}
}

func (f *fakeUserRepo) Create(_ context.Context, user *model.User) (*model.User, error) {
	if _, taken := f.byEmail[user.Email]; taken {
		return nil, repository.ErrEmailTaken
	}
	user.ID = uuid.New()
	user.CreatedAt = time.Now()
	user.UpdatedAt = time.Now()
	f.byEmail[user.Email] = user
	f.byID[user.ID] = user
	return user, nil
}

func (f *fakeUserRepo) GetByEmail(_ context.Context, email string) (*model.User, error) {
	user, ok := f.byEmail[email]
	if !ok {
		return nil, repository.ErrUserNotFound
	}
	return user, nil
}

func (f *fakeUserRepo) GetByID(_ context.Context, id uuid.UUID) (*model.User, error) {
	user, ok := f.byID[id]
	if !ok {
		return nil, repository.ErrUserNotFound
	}
	return user, nil
}

func (f *fakeUserRepo) List(_ context.Context) ([]*model.User, error) {
	users := make([]*model.User, 0, len(f.byEmail))
	for _, user := range f.byEmail {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool { return users[i].Email < users[j].Email })
	return users, nil
}

func (f *fakeUserRepo) ListByEmailDomain(_ context.Context, domain string) ([]*model.User, error) {
	users := make([]*model.User, 0)
	for _, user := range f.byEmail {
		if strings.HasSuffix(user.Email, "@"+domain) {
			users = append(users, user)
		}
	}
	sort.Slice(users, func(i, j int) bool { return users[i].Email < users[j].Email })
	return users, nil
}

func (f *fakeUserRepo) Delete(_ context.Context, id uuid.UUID) error {
	user, ok := f.byID[id]
	if !ok {
		return repository.ErrUserNotFound
	}
	delete(f.byID, id)
	delete(f.byEmail, user.Email)
	return nil
}

// fakeTaskRepo is an in-memory TaskRepository for seed tests,
// owner-scoped like the real one.
type fakeTaskRepo struct {
	byOwner map[uuid.UUID]map[uuid.UUID]*model.Task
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

func newTestSeed(t *testing.T) (*fakeUserRepo, *fakeTaskRepo, *service.AuthService, *service.TaskService) {
	t.Helper()
	users := newFakeUserRepo()
	tasks := newFakeTaskRepo()
	auth := service.NewAuthService(users, "test-secret", time.Hour)
	return users, tasks, auth, service.NewTaskService(tasks, users)
}

func TestSeedCreatesUsersAndTasks(t *testing.T) {
	users, _, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	res, err := Seed(ctx, users, auth, taskService, true)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if res.UsersCreated != 3 || res.UsersSkipped != 0 {
		t.Fatalf("users: created %d skipped %d, want 3 and 0", res.UsersCreated, res.UsersSkipped)
	}
	if res.TasksCreated != 6 || res.TasksSkipped != 0 {
		t.Fatalf("tasks: created %d skipped %d, want 6 and 0", res.TasksCreated, res.TasksSkipped)
	}

	// The documented password really logs each seed user in.
	for _, u := range seedUsers {
		if _, _, err := auth.Login(ctx, model.LoginInput{Email: u.Email, Password: Password}); err != nil {
			t.Fatalf("login %s with seed password: %v", u.Email, err)
		}
	}

	// Two tasks per owner, across all five statuses.
	wantStatus := map[string]int{
		model.StatusDone: 1, model.StatusReview: 1, model.StatusDoing: 1,
		model.StatusTodo: 1, model.StatusBacklog: 2,
	}
	gotStatus := map[string]int{}
	for _, u := range seedUsers {
		user, err := users.GetByEmail(ctx, u.Email)
		if err != nil {
			t.Fatalf("get %s: %v", u.Email, err)
		}
		listed, err := taskService.List(ctx, user.ID, model.ListOptions{})
		if err != nil {
			t.Fatalf("list %s: %v", u.Email, err)
		}
		if len(listed) != 2 {
			t.Fatalf("%s owns %d tasks, want 2", u.Email, len(listed))
		}
		for _, task := range listed {
			gotStatus[task.Status]++
		}
	}
	for status, want := range wantStatus {
		if gotStatus[status] != want {
			t.Fatalf("status %s: got %d tasks, want %d", status, gotStatus[status], want)
		}
	}

	// Spot-check assignees: one assigned across users, one unassigned.
	ali, _ := users.GetByEmail(ctx, "ali@test.local")
	sara, _ := users.GetByEmail(ctx, "sara@test.local")
	aliTasks, _ := taskService.List(ctx, ali.ID, model.ListOptions{})
	for _, task := range aliTasks {
		if task.Title == "Set up team repo" {
			if task.AssigneeID == nil || *task.AssigneeID != sara.ID {
				t.Fatalf("Set up team repo assignee = %v, want Sara", task.AssigneeID)
			}
		}
	}
	kian, _ := users.GetByEmail(ctx, "kian@test.local")
	kianTasks, _ := taskService.List(ctx, kian.ID, model.ListOptions{})
	for _, task := range kianTasks {
		if task.Title == "Update README" && task.AssigneeID != nil {
			t.Fatalf("Update README assignee = %v, want none", task.AssigneeID)
		}
	}
}

func TestSeedIsIdempotent(t *testing.T) {
	users, _, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	if _, err := Seed(ctx, users, auth, taskService, true); err != nil {
		t.Fatalf("first seed: %v", err)
	}
	res, err := Seed(ctx, users, auth, taskService, true)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if res.UsersCreated != 0 || res.UsersSkipped != 3 {
		t.Fatalf("second seed users: created %d skipped %d, want 0 and 3", res.UsersCreated, res.UsersSkipped)
	}
	if res.TasksCreated != 0 || res.TasksSkipped != 6 {
		t.Fatalf("second seed tasks: created %d skipped %d, want 0 and 6", res.TasksCreated, res.TasksSkipped)
	}
	seeded, _ := users.ListByEmailDomain(ctx, Domain)
	if len(seeded) != 3 {
		t.Fatalf("seed users after two seeds: %d, want 3", len(seeded))
	}
}

func TestSeedRefusesOutsideDev(t *testing.T) {
	users, _, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	if _, err := Seed(ctx, users, auth, taskService, false); !errors.Is(err, ErrNotDev) {
		t.Fatalf("seed outside dev: err = %v, want ErrNotDev", err)
	}
	if seeded, _ := users.ListByEmailDomain(ctx, Domain); len(seeded) != 0 {
		t.Fatalf("seed outside dev created %d users", len(seeded))
	}
}

func TestUnseedRemovesSeedData(t *testing.T) {
	users, tasks, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	if _, err := Seed(ctx, users, auth, taskService, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	res, err := Unseed(ctx, users, taskService, true)
	if err != nil {
		t.Fatalf("unseed: %v", err)
	}
	if res.TasksDeleted != 6 || res.UsersDeleted != 3 {
		t.Fatalf("unseed: deleted %d tasks and %d users, want 6 and 3", res.TasksDeleted, res.UsersDeleted)
	}
	if seeded, _ := users.ListByEmailDomain(ctx, Domain); len(seeded) != 0 {
		t.Fatalf("seed users left after unseed: %d", len(seeded))
	}
	for _, owner := range tasks.byOwner {
		if len(owner) != 0 {
			t.Fatalf("tasks left after unseed")
		}
	}
	// A second unseed is a no-op, not an error.
	res, err = Unseed(ctx, users, taskService, true)
	if err != nil {
		t.Fatalf("second unseed: %v", err)
	}
	if res.TasksDeleted != 0 || res.UsersDeleted != 0 {
		t.Fatalf("second unseed: deleted %d tasks and %d users, want 0 and 0", res.TasksDeleted, res.UsersDeleted)
	}
}

func TestUnseedRefusesOutsideDev(t *testing.T) {
	users, _, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	if _, err := Seed(ctx, users, auth, taskService, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := Unseed(ctx, users, taskService, false); !errors.Is(err, ErrNotDev) {
		t.Fatalf("unseed outside dev: err = %v, want ErrNotDev", err)
	}
	if seeded, _ := users.ListByEmailDomain(ctx, Domain); len(seeded) != 3 {
		t.Fatalf("unseed outside dev removed seed users: %d left", len(seeded))
	}
}

func TestUnseedLeavesRealUsersAlone(t *testing.T) {
	users, _, auth, taskService := newTestSeed(t)
	ctx := context.Background()

	// A real user and their task, with a seed user as assignee.
	real, _, err := auth.Register(ctx, model.RegisterInput{Name: "Real", Email: "real@example.com", Password: "password123"})
	if err != nil {
		t.Fatalf("register real user: %v", err)
	}
	if _, err := Seed(ctx, users, auth, taskService, true); err != nil {
		t.Fatalf("seed: %v", err)
	}
	sara, _ := users.GetByEmail(ctx, "sara@test.local")
	realTask, err := taskService.Create(ctx, real.ID, model.CreateTaskInput{
		Title: "Real work", Status: model.StatusTodo, AssigneeID: &sara.ID,
	})
	if err != nil {
		t.Fatalf("create real task: %v", err)
	}
	if _, err := Unseed(ctx, users, taskService, true); err != nil {
		t.Fatalf("unseed: %v", err)
	}
	if _, err := users.GetByEmail(ctx, "real@example.com"); err != nil {
		t.Fatalf("real user gone after unseed: %v", err)
	}
	if _, err := taskService.Get(ctx, real.ID, realTask.ID); err != nil {
		t.Fatalf("real task gone after unseed: %v", err)
	}
}
