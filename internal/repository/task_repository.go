package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mohebro/task-manager-backend/internal/model"
)

var ErrTaskNotFound = errors.New("task not found")

// ErrAssigneeNotFound is returned when a task names an assignee
// that does not exist: by Create when the foreign key fails (the
// assignee was deleted after the service checked it), and by the
// service when its own check finds no such user.
var ErrAssigneeNotFound = errors.New("assignee not found")

// TaskRepository stores tasks. Every method is scoped to the
// owner: a task is only visible to the user who created it.
type TaskRepository interface {
	Create(ctx context.Context, task *model.Task) (*model.Task, error)
	GetByID(ctx context.Context, ownerID, id uuid.UUID) (*model.Task, error)
	ListByOwner(ctx context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error)
	Update(ctx context.Context, task *model.Task) (*model.Task, error)
	Delete(ctx context.Context, ownerID, id uuid.UUID) error
}

type PostgresTaskRepository struct {
	pool *pgxpool.Pool
}

func NewPostgresTaskRepository(pool *pgxpool.Pool) *PostgresTaskRepository {
	return &PostgresTaskRepository{pool: pool}
}

const taskColumns = "id, owner_id, assignee_id, title, description, status, created_at, updated_at"

func scanTask(row pgx.Row) (*model.Task, error) {
	var t model.Task
	err := row.Scan(
		&t.ID, &t.OwnerID, &t.AssigneeID, &t.Title, &t.Description,
		&t.Status, &t.CreatedAt, &t.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *PostgresTaskRepository) Create(ctx context.Context, task *model.Task) (*model.Task, error) {
	row := r.pool.QueryRow(ctx,
		"INSERT INTO tasks (owner_id, assignee_id, title, description, status) VALUES ($1, $2, $3, $4, $5) RETURNING "+taskColumns,
		task.OwnerID, task.AssigneeID, task.Title, task.Description, task.Status,
	)
	created, err := scanTask(row)
	if err != nil {
		// The service checks the assignee first, but the assignee
		// can be deleted between that check and this insert. A
		// foreign-key failure here is the assignee, not the owner:
		// the owner is the authenticated caller and users cannot
		// be deleted, so the owner key cannot fail this way.
		if isForeignKeyViolation(err) {
			return nil, ErrAssigneeNotFound
		}
		return nil, err
	}
	return created, nil
}

// isForeignKeyViolation reports a Postgres 23503 error, the same
// errors.As pattern as isUniqueViolation in user_repository.go.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func (r *PostgresTaskRepository) GetByID(ctx context.Context, ownerID, id uuid.UUID) (*model.Task, error) {
	row := r.pool.QueryRow(ctx,
		"SELECT "+taskColumns+" FROM tasks WHERE owner_id = $1 AND id = $2",
		ownerID, id,
	)
	task, err := scanTask(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	return task, err
}

func (r *PostgresTaskRepository) ListByOwner(ctx context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error) {
	if opts.Limit == 0 {
		opts.Limit = model.DefaultListLimit
	}
	query := "SELECT " + taskColumns + " FROM tasks WHERE owner_id = $1"
	args := []any{ownerID}
	if opts.Status != "" {
		query += " AND status = $2"
		args = append(args, opts.Status)
	}
	// created_at alone is not a deterministic order: two tasks made
	// in the same instant would come back in any order. id breaks
	// the tie, so "oldest first" is stable.
	query += fmt.Sprintf(" ORDER BY created_at ASC, id ASC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)
	args = append(args, opts.Limit, opts.Offset)
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tasks := make([]*model.Task, 0)
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return tasks, nil
}

func (r *PostgresTaskRepository) Update(ctx context.Context, task *model.Task) (*model.Task, error) {
	row := r.pool.QueryRow(ctx,
		"UPDATE tasks SET assignee_id = $1, title = $2, description = $3, status = $4, updated_at = NOW() WHERE owner_id = $5 AND id = $6 RETURNING "+taskColumns,
		task.AssigneeID, task.Title, task.Description, task.Status, task.OwnerID, task.ID,
	)
	updated, err := scanTask(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTaskNotFound
	}
	// Same race as in Create: the assignee can be deleted
	// between the service check and this update, so a
	// foreign-key failure here is the assignee, not the owner.
	if isForeignKeyViolation(err) {
		return nil, ErrAssigneeNotFound
	}
	return updated, err
}

func (r *PostgresTaskRepository) Delete(ctx context.Context, ownerID, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		"DELETE FROM tasks WHERE owner_id = $1 AND id = $2",
		ownerID, id,
	)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrTaskNotFound
	}
	return nil
}
