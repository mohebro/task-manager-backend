# Task Manager — Backend

Team task manager for your team. Go, Gin, PostgreSQL, Docker.

PR 1 is scaffold only: the server starts and answers `/health`.
PR 2 adds the users migration and the User model.
PR 3 adds auth: register, login and me with JWT.
PR 4 adds Swagger docs for the auth endpoints.
PR 5 adds structured logging and handler/middleware/config tests.
PR 6 adds tasks: create, list, get, update and delete, all
owner-scoped and behind JWT. Projects, comments and changelog
come after that, one step at a time.
PR 7 adds the web UI, stage 1: a login page and a tasks list page,
server-rendered Go templates in the same style as Hamdast's web
app. Task detail/edit/delete pages come in later PRs.
PR 8 adds a dev-only seed/unseed command for test data
(three fake users and six tasks), plus two user-repository
methods it needs (list by email domain, delete by id).
PR 9 adds GET /users: every user (id, name, email — no password
hash), logged-in only, for the web assignee dropdown.
PR 10 adds the assignee dropdown to the web create-task form:
the assignee field becomes a select built from the user list
("Name (email)"), with Unassigned for no assignee.

## Run locally

```bash
# load env (DATABASE_URL + JWT_SECRET are required now)
set -a; source .env; set +a
go run ./cmd/server
# or
docker compose up --build
```

## Migrations

Migrations are always given as an UP/DOWN pair. `docker compose up`
applies them automatically with the `migrate` service: it waits for
the db to be healthy, then runs `up`.

```bash
docker compose up -d
docker compose logs migrate --tail 20
# check the table
docker compose exec db psql -U taskmanager -d taskmanager -c "\d users"
```

To roll back manually with `psql` (drops the users table, restores
the previous schema):

```bash
psql "$DATABASE_URL" -f migrations/001_create_users.down.sql
```

## Auth

- `POST /auth/register` — `{"name","email","password"}` (password at least 8 chars) → 201 with `{"user","token"}`
- `POST /auth/login` — `{"email","password"}` → 200 with `{"user","token"}`; wrong email or password both give 401 without saying which
- `GET /auth/me` — needs `Authorization: Bearer <token>` → 200 with the user, no token needed in the body
- `GET /users` — needs `Authorization: Bearer <token>` → 200 with every user (`id`, `name`, `email`), email first; the list the assignee dropdown is built from

Test with curl (after `docker compose up`):

```bash
curl -X POST http://localhost:8080/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"name":"Mohsen","email":"mohsen@example.com","password":"password123"}'
# copy the token from the answer, then:
curl http://localhost:8080/auth/me \
  -H 'Authorization: Bearer <token>'
# and without a token it must be 401:
curl http://localhost:8080/auth/me
```

The server refuses to start without `JWT_SECRET`. In Docker Compose a
dev-only default is set; set a real `JWT_SECRET` in `.env` for anything
beyond local testing.

## Tasks

All task routes need `Authorization: Bearer <token>`, and every task
belongs to the user who created it — another user's tasks look like
they do not exist at all (404).

- `POST /tasks` — `{"title","description","status","assignee_id"}` → 201 with the task; `status` defaults to `backlog`, `assignee_id` may be left out; empty title or bad status give 400, an unknown assignee gives 400
- `GET /tasks` — your tasks, oldest first → 200; `?status=doing` filters by one status, an invalid status gives 400; `?limit=10&offset=20` pages through them (limit 1–100, default 50; offset default 0; a bad value gives 400)
- `GET /tasks/:id` — one task → 200, or 404
- `PATCH /tasks/:id` — only the fields you send change (`{"title","description","status","assignee_id","clear_assignee"}`) → 200, or 400/404; an empty body is a 400, and `clear_assignee` together with `assignee_id` is a 400
- `DELETE /tasks/:id` — removes the task → 204, no body, or 404

Test with curl (after `docker compose up`, with a token from `/auth/register`):

```bash
curl -X POST http://localhost:8080/tasks \
  -H 'Authorization: Bearer <token>' \
  -H 'Content-Type: application/json' \
  -d '{"title":"Write the API","status":"todo"}'
# copy the task id, then:
curl http://localhost:8080/tasks -H 'Authorization: Bearer <token>'
curl http://localhost:8080/tasks/<id> -H 'Authorization: Bearer <token>'
curl -X PATCH http://localhost:8080/tasks/<id> \
  -H 'Authorization: Bearer <token>' \
  -H 'Content-Type: application/json' \
  -d '{"status":"doing"}'
curl -X DELETE http://localhost:8080/tasks/<id> \
  -H 'Authorization: Bearer <token>'
# and without a token it must be 401:
curl http://localhost:8080/tasks
```

Status moves `backlog` → `todo` → `doing` → `review` → `done`.

## Web UI

Server-rendered pages (Go templates, Hamdast style) for the
browser — no JavaScript, no separate frontend. Stage 1 is login
plus the tasks list; task detail/edit/delete pages come later.

- `GET /login` — the login form; already logged in goes to `/`
- `POST /login` — signs in through the same auth service as the
  JSON login, and sets the JWT in the HttpOnly
  `task_manager_token` cookie (lives as long as the token,
  24 hours by default). A wrong email or password re-renders the
  page with a 401 and sets no cookie.
- `POST /logout` — clears the cookie, back to `/login`
- `GET /` — your tasks, oldest first, with the create-task form
  (title + status, assignee user id optional) on the same page;
  `?status=` filters, `?limit=&offset=` pages, the same as
  `GET /tasks`. Without a valid cookie it redirects to `/login`.
- `POST /tasks/new` — creates the task from the form, then
  redirects to `/`. A validation error re-renders the list with
  the error and the submitted values kept.

The JSON API is untouched: it still takes `Authorization: Bearer
<token>` and never reads the cookie. The cookie has no `Secure`
flag yet — local dev runs over plain HTTP; set it when the app
runs behind TLS.

Try it after `docker compose up` (register first through the
API, then open http://localhost:8080/ and log in):

```bash
curl -X POST http://localhost:8080/auth/register \
  -H 'Content-Type: application/json' \
  -d '{"name":"Mohsen","email":"mohsen@example.com","password":"password123"}'
# open http://localhost:8080/ in the browser and log in
```

## Seed data (dev only)

For trying the app out, `seed` creates a fake team — three users
and six tasks between them — and `unseed` removes them again:

```bash
# with docker compose up running:
docker compose exec app ./server seed
docker compose exec app ./server unseed
# or locally (APP_ENV=dev in .env):
go run ./cmd/server seed
```

Both commands refuse to run unless `APP_ENV=dev`, so seed data
can never land in production by accident. The seed users are
`ali@test.local`, `sara@test.local` and `kian@test.local`, all with
the password `test1234`. Seeding twice is safe: users and tasks
that already exist are skipped. `unseed` deletes every task owned
by a `@test.local` user first, then the users themselves; tasks
owned by anyone else are untouched (a seed user who was only the
assignee just loses the assignee).

## API docs (Swagger)

After `docker compose up`, open http://localhost:8080/swagger/index.html —
all three auth endpoints and all five task endpoints are there, and
`/auth/me` can be tried with the Authorize button (type `Bearer <token>`).

Docs are generated from the annotations on `main` and the auth and
task handlers. After changing an annotation, regenerate — never edit
`docs/` by hand:

```bash
go install github.com/swaggo/swag/cmd/swag@v1.16.4
swag init -g cmd/server/main.go
```

Trying the secured endpoint (`GET /auth/me`): it takes no body or
query input — the user id comes from the token, so it correctly shows
no parameters. The token goes in through the **Authorize** button at
the top of the page, not through the endpoint itself:

1. Try `POST /auth/register` (or `/auth/login`) and copy the token.
2. Click **Authorize** at the top, enter `Bearer <token>` — the word
   `Bearer`, a space, then the token. Just the token alone gives 401,
   because this auth type sends the value verbatim, without adding
   `Bearer` for you.
3. Try `GET /auth/me` — it sends `Authorization: Bearer <token>`.

The `swag` CLI and the `swag` library must be the same version (v1.16.4):
a newer CLI generates `docs.go` the older library cannot compile.

Annotations are read at generation time, so they cannot use `.env`
variables: `@host localhost:8080` is baked into `docs/` when you run
`swag init`. The runtime override is `SWAGGER_HOST` — when set, `main`
writes it into `docs.SwaggerInfo.Host` before the server starts, so the
UI calls the right host on a server. Leave it empty locally.

## Logging

Logs are one JSON line per request, to stdout:

```json
{"time":"...","level":"INFO","msg":"http request","request_id":"...","method":"POST","path":"/auth/login","status":200,"duration_ms":12}
```

Every request gets an id (`X-Request-ID` response header) so a client
report can be matched to a log line. A 500 is always logged server-side
with the full error and the request id; the client sees the exact error
only when `APP_ENV=dev`, otherwise a generic message plus the request
id. Passwords and tokens are never logged. `LOG_LEVEL` is `debug`,
`info` (default), `warn` or `error`.

Watch the logs while testing:

```bash
docker compose logs -f app
```

## Endpoints

- `GET /health` — `{"status":"ok"}`
- `POST /tasks`, `GET /tasks`, `GET /tasks/:id`, `PATCH /tasks/:id`, `DELETE /tasks/:id` — see Tasks above

## Checks

```bash
gofmt -l . && go vet ./... && go test ./...
```
