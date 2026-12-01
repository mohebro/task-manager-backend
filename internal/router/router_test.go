// Tests for the real router wiring in router.go.
//
// The handler tests build their own engine, so they never prove
// that /tasks is actually behind AuthMiddleware in the router.
// These tests go through router.New. The with-token test below
// is the real detector of a missing middleware: without it, a
// request with a good token reaches the handler with no owner
// in context, so taskOwnerID answers 401 instead of 201/200.
// The no-token cases do not detect that on their own — they
// still return 401 without the middleware, because the handler
// itself rejects a request with no owner.
package router_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/handler"
	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/router"
)

// fakeAuthService only needs ParseToken for these tests: the
// middleware calls it for a request with a token, never for one
// without. Register and Login are never called here.
type fakeAuthService struct {
	ownerID uuid.UUID
}

func (f *fakeAuthService) Register(_ context.Context, _ model.RegisterInput) (*model.User, string, error) {
	return nil, "", errors.New("unused")
}

func (f *fakeAuthService) Login(_ context.Context, _ model.LoginInput) (*model.User, string, error) {
	return nil, "", errors.New("unused")
}

func (f *fakeAuthService) ParseToken(token string) (uuid.UUID, error) {
	if token == "good-token" {
		return f.ownerID, nil
	}
	return uuid.Nil, errors.New("bad token")
}

// fakeUserRepo is only stored by the auth handler; the /me route
// is not exercised here, so every lookup reports not found.
type fakeUserRepo struct{}

func (f *fakeUserRepo) Create(_ context.Context, user *model.User) (*model.User, error) {
	return user, nil
}

func (f *fakeUserRepo) GetByEmail(_ context.Context, _ string) (*model.User, error) {
	return nil, repository.ErrUserNotFound
}

func (f *fakeUserRepo) GetByID(_ context.Context, _ uuid.UUID) (*model.User, error) {
	return nil, repository.ErrUserNotFound
}

func (f *fakeUserRepo) ListByEmailDomain(_ context.Context, _ string) ([]*model.User, error) {
	return nil, nil
}

func (f *fakeUserRepo) Delete(_ context.Context, _ uuid.UUID) error {
	return repository.ErrUserNotFound
}

// fakeTaskService returns one fixed task for every call.
type fakeTaskService struct {
	task *model.Task
}

func (f *fakeTaskService) Create(_ context.Context, _ uuid.UUID, _ model.CreateTaskInput) (*model.Task, error) {
	return f.task, nil
}

func (f *fakeTaskService) Get(_ context.Context, _, _ uuid.UUID) (*model.Task, error) {
	return f.task, nil
}

func (f *fakeTaskService) List(_ context.Context, _ uuid.UUID, _ model.ListOptions) ([]*model.Task, error) {
	return []*model.Task{f.task}, nil
}

func (f *fakeTaskService) Update(_ context.Context, _, _ uuid.UUID, _ model.UpdateTaskInput) (*model.Task, error) {
	return f.task, nil
}

func (f *fakeTaskService) Delete(_ context.Context, _, _ uuid.UUID) error {
	return nil
}

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ownerID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	auth := handler.NewAuthHandler(&fakeAuthService{ownerID: ownerID}, &fakeUserRepo{}, logger, false)
	task := &model.Task{
		ID:      uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		OwnerID: ownerID,
		Title:   "Write the API",
		Status:  model.StatusBacklog,
	}
	tasks := handler.NewTaskHandler(&fakeTaskService{task: task}, logger, false)
	return router.New(auth, tasks, logger)
}

func doRouterRequest(t *testing.T, r *gin.Engine, method, path, body, token string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRouterTasksRequireAuth(t *testing.T) {
	r := newTestRouter(t)
	taskID := "/tasks/22222222-2222-2222-2222-222222222222"
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"create", http.MethodPost, "/tasks", `{"title":"Write the API"}`},
		{"list", http.MethodGet, "/tasks", ""},
		{"get", http.MethodGet, taskID, ""},
		{"update", http.MethodPatch, taskID, `{"status":"doing"}`},
		{"delete", http.MethodDelete, taskID, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := doRouterRequest(t, r, tc.method, tc.path, tc.body, "")
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (body %s)", w.Code, w.Body.String())
			}
		})
	}
}

func TestRouterTasksWithToken(t *testing.T) {
	r := newTestRouter(t)

	w := doRouterRequest(t, r, http.MethodPost, "/tasks", `{"title":"Write the API"}`, "good-token")
	if w.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201 (body %s)", w.Code, w.Body.String())
	}
	var created model.Task
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.ID.String() != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("create id = %v, want the fake task", created.ID)
	}

	w = doRouterRequest(t, r, http.MethodGet, "/tasks", "", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("list status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	var listed []*model.Task
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed) != 1 {
		t.Fatalf("list len = %d, want 1", len(listed))
	}
}
