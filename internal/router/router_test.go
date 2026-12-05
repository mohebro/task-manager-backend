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
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/handler"
	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/router"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// fakeAuthService only needs ParseToken for these tests: the
// middleware calls it for a request with a token, never for one
// without. Register is never called here. Login is called by the
// web login form.
type fakeAuthService struct {
	ownerID    uuid.UUID
	loginToken string
	loginErr   error
}

func (f *fakeAuthService) Register(_ context.Context, _ model.RegisterInput) (*model.User, string, error) {
	return nil, "", errors.New("unused")
}

func (f *fakeAuthService) Login(_ context.Context, _ model.LoginInput) (*model.User, string, error) {
	if f.loginErr != nil {
		return nil, "", f.loginErr
	}
	return nil, f.loginToken, nil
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

func (f *fakeUserRepo) List(_ context.Context) ([]*model.User, error) {
	return nil, nil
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
	return newTestRouterWithLogin(t, "good-token", nil)
}

// newTestRouterWithLogin builds the real router with a fake auth
// service whose Login returns loginToken (or loginErr). The web
// login sets that token in the cookie, and ParseToken accepts it.
func newTestRouterWithLogin(t *testing.T, loginToken string, loginErr error) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ownerID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	authSvc := &fakeAuthService{ownerID: ownerID, loginToken: loginToken, loginErr: loginErr}
	auth := handler.NewAuthHandler(authSvc, &fakeUserRepo{}, logger, false)
	task := &model.Task{
		ID:      uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		OwnerID: ownerID,
		Title:   "Write the API",
		Status:  model.StatusBacklog,
	}
	tasks := handler.NewTaskHandler(&fakeTaskService{task: task}, logger, false)
	web := handler.NewWebHandler(authSvc, &fakeTaskService{task: task}, &fakeUserRepo{}, logger, false, time.Hour)
	return router.New(auth, tasks, web, logger)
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

func TestRouterUsersRequireAuth(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterRequest(t, r, http.MethodGet, "/users", "", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %s)", w.Code, w.Body.String())
	}
}

func TestRouterUsersWithToken(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterRequest(t, r, http.MethodGet, "/users", "", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	var listed []model.PublicUser
	if err := json.Unmarshal(w.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if listed == nil {
		t.Fatalf("list is null, want an empty array")
	}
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

// The web pages use the login cookie, not the Bearer header.
// webTokenCookie is unexported in the handler package, so these
// tests use its literal name: "task_manager_token".
const routerTestCookie = "task_manager_token"

func doRouterWebRequest(t *testing.T, r *gin.Engine, method, path string, form url.Values, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if form != nil {
		reader = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, path, reader)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: routerTestCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestRouterWebListRedirectsWithoutCookie(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterWebRequest(t, r, http.MethodGet, "/", nil, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestRouterWebListWithCookie(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterWebRequest(t, r, http.MethodGet, "/", nil, "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Write the API") {
		t.Fatalf("list page has no task title: %s", w.Body.String())
	}
}

func TestRouterWebLoginSetsCookie(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterWebRequest(t, r, http.MethodPost, "/login", url.Values{
		"email":    {"mohsen@example.com"},
		"password": {"password123"},
	}, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Fatalf("location = %q, want /", loc)
	}
	if cookie := w.Header().Get("Set-Cookie"); !strings.Contains(cookie, routerTestCookie+"=good-token") {
		t.Fatalf("want login cookie with good-token, got %q", cookie)
	}
}

func TestRouterWebLoginBadCredentialsSetsNoCookie(t *testing.T) {
	r := newTestRouterWithLogin(t, "", service.ErrInvalidCredentials)
	w := doRouterWebRequest(t, r, http.MethodPost, "/login", url.Values{
		"email":    {"mohsen@example.com"},
		"password": {"wrong"},
	}, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %s)", w.Code, w.Body.String())
	}
	if cookie := w.Header().Get("Set-Cookie"); cookie != "" {
		t.Fatalf("bad login must set no cookie, got %q", cookie)
	}
}

func TestRouterWebCreateTask(t *testing.T) {
	r := newTestRouter(t)
	w := doRouterWebRequest(t, r, http.MethodPost, "/tasks/new", url.Values{
		"title":  {"Write the API"},
		"status": {"todo"},
	}, "good-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Fatalf("location = %q, want /", loc)
	}
}
