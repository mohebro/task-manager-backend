// TestPostgresUserRepositorySeedMethods runs the two user
// repository methods the seed command needs against a real
// Postgres. It is skipped unless TEST_DATABASE_URL is set, e.g.
// in CI, where the workflow sets it to the Postgres service:
//
//	TEST_DATABASE_URL=<redacted>
//
// The test applies migration 001 itself (by reading the .up.sql
// file, not by the migrate tool, so it never touches the
// schema_migrations table), then rolls it back with the .down.sql
// file, so the CI migrate round-trip step that runs after
// `go test` still starts from an empty database.
package repository_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
)

func TestPostgresUserRepositorySeedMethods(t *testing.T) {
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
	defer func() {
		execSQLFile(t, ctx, pool, filepath.Join(migrations, "001_create_users.down.sql"))
	}()

	users := repository.NewPostgresUserRepository(pool)
	ali, err := users.Create(ctx, &model.User{Name: "Ali", Email: "ali@test.local", PasswordHash: "x"})
	if err != nil {
		t.Fatalf("create ali: %v", err)
	}
	sara, err := users.Create(ctx, &model.User{Name: "Sara", Email: "sara@test.local", PasswordHash: "x"})
	if err != nil {
		t.Fatalf("create sara: %v", err)
	}
	if _, err := users.Create(ctx, &model.User{Name: "Real", Email: "real@example.com", PasswordHash: "x"}); err != nil {
		t.Fatalf("create real: %v", err)
	}

	seeded, err := users.ListByEmailDomain(ctx, "test.local")
	if err != nil {
		t.Fatalf("list test.local: %v", err)
	}
	if len(seeded) != 2 {
		t.Fatalf("test.local users: %d, want 2", len(seeded))
	}
	if seeded[0].Email != "ali@test.local" || seeded[1].Email != "sara@test.local" {
		t.Fatalf("test.local users in order: %q, %q", seeded[0].Email, seeded[1].Email)
	}
	other, err := users.ListByEmailDomain(ctx, "example.com")
	if err != nil {
		t.Fatalf("list example.com: %v", err)
	}
	if len(other) != 1 || other[0].Email != "real@example.com" {
		t.Fatalf("example.com users: %d, want 1 (real@example.com)", len(other))
	}

	if err := users.Delete(ctx, ali.ID); err != nil {
		t.Fatalf("delete ali: %v", err)
	}
	if _, err := users.GetByID(ctx, ali.ID); !errors.Is(err, repository.ErrUserNotFound) {
		t.Fatalf("get deleted ali: err = %v, want ErrUserNotFound", err)
	}
	if err := users.Delete(ctx, ali.ID); !errors.Is(err, repository.ErrUserNotFound) {
		t.Fatalf("delete ali again: err = %v, want ErrUserNotFound", err)
	}
	seeded, err = users.ListByEmailDomain(ctx, "test.local")
	if err != nil {
		t.Fatalf("list test.local after delete: %v", err)
	}
	if len(seeded) != 1 || seeded[0].ID != sara.ID {
		t.Fatalf("test.local users after delete: %d, want 1 (sara)", len(seeded))
	}
}
