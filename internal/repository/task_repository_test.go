// TestPostgresTaskRepository runs the task repository against a
// real Postgres. It is skipped unless TEST_DATABASE_URL is set,
// e.g. in CI, where the workflow sets it to the Postgres service:
//
//	TEST_DATABASE_URL=<redacted>
//
// The test applies migrations 001+002 itself (by reading the .up.sql
// files, not by the migrate tool, so it never touches the
// schema_migrations table), then rolls them back with the .down.sql
// files, so the CI migrate round-trip step that runs after
// `go test` still starts from an empty database.
package repository_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
)

func execSQLFile(t *testing.T, ctx context.Context, pool *pgxpool.Pool, path string) {
	t.Helper()
	sql, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if _, err := pool.Exec(ctx, string(sql)); err != nil {
		t.Fatalf("exec %s: %v", path, err)
	}
}

func TestPostgresTaskRepository(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	migrations := filepath.Join("..", "..", "migrations")
	execSQLFile(t, ctx, pool, filepath.Join(migrations, "001_create_users.up.sql"))
	execSQLFile(t, ctx, pool, filepath.Join(migrations, "002_create_tasks.up.sql"))
	defer func() {
		execSQLFile(t, ctx, pool, filepath.Join(migrations, "002_create_tasks.down.sql"))
		execSQLFile(t, ctx, pool, filepath.Join(migrations, "001_create_users.down.sql"))
	}()

	users := repository.NewPostgresUserRepository(pool)
	tasks := repository.NewPostgresTaskRepository(pool)

	owner, err := users.Create(ctx, &model.User{Name: "Mohsen", Email: "mohsen@example.com", PasswordHash: "x"})
	if err != nil {
		t.Fatalf("create owner: %v", err)
	}
	assignee, err := users.Create(ctx, &model.User{Name: "Sara", Email: "sara@example.com", PasswordHash: "x"})
	if err != nil {
		t.Fatalf("create assignee: %v", err)
	}

	created, err := tasks.Create(ctx, &model.Task{
		OwnerID: owner.ID, AssigneeID: &assignee.ID,
		Title: "Write the API", Status: "doing",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if created.ID == uuid.Nil {
		t.Fatal("create task: id not filled")
	}
	if created.Status != "doing" || created.CreatedAt.IsZero() {
		t.Fatalf("create task: got %+v", created)
	}
	if *created.AssigneeID != assignee.ID {
		t.Fatalf("create task: assignee = %v, want %v", created.AssigneeID, assignee.ID)
	}

	got, err := tasks.GetByID(ctx, owner.ID, created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if got.Title != "Write the API" {
		t.Fatalf("get task: title = %q", got.Title)
	}

	// Another owner's task looks like it does not exist.
	if _, err := tasks.GetByID(ctx, assignee.ID, created.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("get as other owner: got %v, want ErrTaskNotFound", err)
	}

	// Update and Delete as another owner must fail the same way,
	// and leave the row untouched: the owner scoping lives in the
	// SQL, so only a test against the real database proves it.
	hacked := *created
	hacked.OwnerID = assignee.ID
	hacked.Title = "Hacked"
	hacked.Status = "done"
	if _, err := tasks.Update(ctx, &hacked); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("update as other owner: got %v, want ErrTaskNotFound", err)
	}
	unchanged, err := tasks.GetByID(ctx, owner.ID, created.ID)
	if err != nil {
		t.Fatalf("get after other-owner update: %v", err)
	}
	if unchanged.Title != "Write the API" || unchanged.Status != "doing" {
		t.Fatalf("update as other owner changed the row: got %+v", unchanged)
	}
	if err := tasks.Delete(ctx, assignee.ID, created.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("delete as other owner: got %v, want ErrTaskNotFound", err)
	}
	if _, err := tasks.GetByID(ctx, owner.ID, created.ID); err != nil {
		t.Fatalf("get after other-owner delete: %v", err)
	}

	// List as another owner must not return the first owner's tasks.
	others, err := tasks.ListByOwner(ctx, assignee.ID, model.ListOptions{})
	if err != nil {
		t.Fatalf("list as other owner: %v", err)
	}
	if len(others) != 0 {
		t.Fatalf("list as other owner: got %d tasks, want 0", len(others))
	}

	// A task naming an assignee that does not exist must be a 400
	// at the API, not a raw foreign-key 500: the repository maps
	// the 23503 failure to ErrAssigneeNotFound.
	ghost := uuid.New()
	if _, err := tasks.Create(ctx, &model.Task{
		OwnerID: owner.ID, AssigneeID: &ghost,
		Title: "Ghost assignee", Status: "backlog",
	}); !errors.Is(err, repository.ErrAssigneeNotFound) {
		t.Fatalf("create with unknown assignee: got %v, want ErrAssigneeNotFound", err)
	}

	if _, err := tasks.Create(ctx, &model.Task{
		OwnerID: owner.ID, AssigneeID: &assignee.ID,
		Title: "Second", Status: "backlog",
	}); err != nil {
		t.Fatalf("create second task: %v", err)
	}
	all, err := tasks.ListByOwner(ctx, owner.ID, model.ListOptions{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list all: got %d, err %v", len(all), err)
	}
	doing, err := tasks.ListByOwner(ctx, owner.ID, model.ListOptions{Status: "doing"})
	if err != nil || len(doing) != 1 {
		t.Fatalf("list doing: got %d, err %v", len(doing), err)
	}

	got.Status = "review"
	updated, err := tasks.Update(ctx, got)
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Status != "review" {
		t.Fatalf("update task: status = %q, want review", updated.Status)
	}

	if err := tasks.Delete(ctx, owner.ID, created.ID); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if _, err := tasks.GetByID(ctx, owner.ID, created.ID); !errors.Is(err, repository.ErrTaskNotFound) {
		t.Fatalf("get after delete: got %v, want ErrTaskNotFound", err)
	}

	// Two tasks with the exact same created_at must still come back
	// in a stable order: id breaks the tie, so "oldest first" is
	// deterministic. No other task is in status done at this point,
	// so the filter returns exactly these two.
	firstID := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	secondID := uuid.MustParse("44444444-4444-4444-4444-444444444444")
	for _, id := range []uuid.UUID{secondID, firstID} {
		if _, err := pool.Exec(ctx,
			"INSERT INTO tasks (id, owner_id, title, status, created_at, updated_at) VALUES ($1, $2, $3, 'done', '2026-01-01 00:00:00+00', '2026-01-01 00:00:00+00')",
			id, owner.ID, "Tie "+id.String()); err != nil {
			t.Fatalf("insert tie task: %v", err)
		}
	}
	tied, err := tasks.ListByOwner(ctx, owner.ID, model.ListOptions{Status: "done"})
	if err != nil || len(tied) != 2 {
		t.Fatalf("list tied: got %d, err %v", len(tied), err)
	}
	if tied[0].ID != firstID || tied[1].ID != secondID {
		t.Fatalf("list tied: got %v then %v, want id order", tied[0].ID, tied[1].ID)
	}

	// Update naming an assignee deleted after the task was made
	// must map the 23503 failure to ErrAssigneeNotFound, same as
	// Create: the assignee row is deleted directly, then the task
	// is updated to name them again.
	fkTask, err := tasks.Create(ctx, &model.Task{
		OwnerID: owner.ID, AssigneeID: &assignee.ID,
		Title: "FK update", Status: "backlog",
	})
	if err != nil {
		t.Fatalf("create fk task: %v", err)
	}
	if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id = $1", assignee.ID); err != nil {
		t.Fatalf("delete assignee: %v", err)
	}
	fkTask.Title = "FK update renamed"
	if _, err := tasks.Update(ctx, fkTask); !errors.Is(err, repository.ErrAssigneeNotFound) {
		t.Fatalf("update with deleted assignee: got %v, want ErrAssigneeNotFound", err)
	}
}
