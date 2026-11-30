-- Migration UP: 002_create_tasks
-- Tasks belong to one owner (the user who created them) and may
-- be assigned to one team member. Status follows the Hamdast
-- task model: backlog -> todo -> doing -> review -> done.

CREATE TABLE tasks (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    owner_id    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    assignee_id UUID REFERENCES users(id) ON DELETE SET NULL,
    title       TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    status      TEXT NOT NULL DEFAULT 'backlog',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),

    CONSTRAINT chk_tasks_title_not_empty
        CHECK (char_length(btrim(title)) > 0),
    CONSTRAINT chk_tasks_status
        CHECK (status IN ('backlog', 'todo', 'doing', 'review', 'done'))
);

CREATE INDEX idx_tasks_owner_id ON tasks (owner_id);
CREATE INDEX idx_tasks_owner_status ON tasks (owner_id, status);
