package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mohebro/task-manager-backend/internal/model"
)

var ErrTaskNotFound = errors.New("task not found")

// TaskRepository stores tasks. Every method is scoped to the
// owner: a task is only visible to the user who created it.
type TaskRepository interface {
	Create(ctx context.Context, task *model.Task) (*model.Task, error)
	GetByID(ctx context.Context, ownerID, id uuid.UUID) (*model.Task, error)
	ListByOwner(ctx context.Context, ownerID uuid.UUID, status string) ([]*model.Task, error)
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
	return scanTask(row)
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

func (r *PostgresTaskRepository) ListByOwner(ctx context.Context, ownerID uuid.UUID, status string) ([]*model.Task, error) {
	var rows pgx.Rows
	var err error
	if status == "" {
		rows, err = r.pool.Query(ctx,
			"SELECT "+taskColumns+" FROM tasks WHERE owner_id = $1 ORDER BY created_at ASC",
			ownerID,
		)
	} else {
		rows, err = r.pool.Query(ctx,
			"SELECT "+taskColumns+" FROM tasks WHERE owner_id = $1 AND status = $2 ORDER BY created_at ASC",
			ownerID, status,
		)
	}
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
