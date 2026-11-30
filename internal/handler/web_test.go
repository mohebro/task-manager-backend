// Web tests (Hamdast style): httptest through an engine wired
// like router.New, with the fake auth and task services. The
// router tests prove the real router serves these pages; these
// tests prove the pages behave.
package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// newWebTestEngine wires the web routes (login, list, create,
// static CSS) around fakes. The stub token always parses to
// testOwnerID when parseErr is nil, like the good-token case in
// the auth middleware tests.
func newWebTestEngine(t *testing.T, authSvc *fakeAuthService, taskSvc *fakeTaskService, dev bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewWebHandler(authSvc, taskSvc, discardLogger(), dev, time.Hour)
	r := gin.New()
	r.Use(RequestLogger(discardLogger()))
	h.RegisterRoutes(r)
	return r
}

func doWebGet(t *testing.T, r *gin.Engine, path, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: webTokenCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func doWebPostForm(t *testing.T, r *gin.Engine, path string, values url.Values, cookie string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		req.AddCookie(&http.Cookie{Name: webTokenCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestWebLoginPageRenders(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/login", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`action="/login"`, `name="email"`, `name="password"`, "Log in"} {
		if !strings.Contains(body, want) {
			t.Fatalf("login page: want body to contain %q, got %s", want, body)
		}
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("login page: want HTML content type, got %q", ct)
	}
}

func TestWebLoginPageRedirectsWhenLoggedIn(t *testing.T) {
	svc := &fakeAuthService{parseID: testOwnerID}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/login", "good-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Fatalf("location = %q, want /", loc)
	}
}

func TestWebLoginSuccessSetsCookie(t *testing.T) {
	svc := &fakeAuthService{loginUser: testUser(), loginToken: "tok-456"}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, false)
	w := doWebPostForm(t, r, "/login", url.Values{
		"email":    {"mohsen@example.com"},
		"password": {"password123"},
	}, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Fatalf("location = %q, want /", loc)
	}
	cookie := w.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, webTokenCookie+"=tok-456") {
		t.Fatalf("want login cookie with tok-456, got %q", cookie)
	}
	if !strings.Contains(cookie, "HttpOnly") {
		t.Fatalf("login cookie must be HttpOnly, got %q", cookie)
	}
	if strings.Contains(cookie, "tok-456") && strings.Contains(w.Body.String(), "tok-456") {
		t.Fatal("login page body must not contain the token")
	}
}

func TestWebLoginBadCredentials(t *testing.T) {
	svc := &fakeAuthService{loginErr: service.ErrInvalidCredentials}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, false)
	w := doWebPostForm(t, r, "/login", url.Values{
		"email":    {"mohsen@example.com"},
		"password": {"wrong"},
	}, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (body %s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "Invalid email or password") {
		t.Fatalf("want invalid-credentials message, got %s", body)
	}
	if !strings.Contains(body, "mohsen@example.com") {
		t.Fatalf("want submitted email kept, got %s", body)
	}
	if cookie := w.Header().Get("Set-Cookie"); cookie != "" {
		t.Fatalf("bad login must set no cookie, got %q", cookie)
	}
}

func TestWebLogoutClearsCookie(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, false)
	w := doWebPostForm(t, r, "/logout", url.Values{}, "good-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
	cookie := w.Header().Get("Set-Cookie")
	if !strings.Contains(cookie, webTokenCookie+"=") || !strings.Contains(cookie, "Max-Age=0") {
		t.Fatalf("want cleared login cookie, got %q", cookie)
	}
}

func TestWebListWithoutCookieRedirectsToLogin(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/", "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestWebListWithBadCookieRedirectsToLogin(t *testing.T) {
	svc := &fakeAuthService{parseErr: errors.New("bad token")}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/", "bad-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestWebListRendersTasks(t *testing.T) {
	task := testTask()
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{listTasks: []*model.Task{task}}
	r := newWebTestEngine(t, svc, tasks, false)
	w := doWebGet(t, r, "/?status=backlog&limit=10&offset=5", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{"Write the API", "backlog", `name="title"`, `action="/tasks/new"`, `name="assignee_id"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("list: want body to contain %q, got %s", want, body)
		}
	}
	if tasks.lastOwner != testOwnerID {
		t.Fatalf("owner = %v, want %v", tasks.lastOwner, testOwnerID)
	}
	if tasks.lastListOpts.Status != "backlog" || tasks.lastListOpts.Limit != 10 || tasks.lastListOpts.Offset != 5 {
		t.Fatalf("opts = %+v, want status backlog limit 10 offset 5", tasks.lastListOpts)
	}
}

func TestWebListEmpty(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "No tasks yet") {
		t.Fatalf("want empty message, got %s", w.Body.String())
	}
}

func TestWebListInvalidStatus(t *testing.T) {
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{listErr: service.ErrInvalidTaskStatus}
	r := newWebTestEngine(t, svc, tasks, false)
	w := doWebGet(t, r, "/?status=blocked", "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "status must be") {
		t.Fatalf("want status error, got %s", w.Body.String())
	}
}

func TestWebListBadLimit(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/?limit=abc", "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "invalid limit") {
		t.Fatalf("want limit error, got %s", w.Body.String())
	}
}

func TestWebCreateTaskForm(t *testing.T) {
	task := testTask()
	assigneeID := "33333333-3333-3333-3333-333333333333"
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{createTask: task}
	r := newWebTestEngine(t, svc, tasks, false)
	w := doWebPostForm(t, r, "/tasks/new", url.Values{
		"title":       {"Write the API"},
		"status":      {"todo"},
		"assignee_id": {assigneeID},
	}, "good-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/" {
		t.Fatalf("location = %q, want /", loc)
	}
	if tasks.createInput.Title != "Write the API" || tasks.createInput.Status != "todo" {
		t.Fatalf("input = %+v, want title Write the API status todo", tasks.createInput)
	}
	if tasks.createInput.AssigneeID == nil || tasks.createInput.AssigneeID.String() != assigneeID {
		t.Fatalf("assignee = %v, want %s", tasks.createInput.AssigneeID, assigneeID)
	}
	if tasks.lastOwner != testOwnerID {
		t.Fatalf("owner = %v, want %v", tasks.lastOwner, testOwnerID)
	}
}

func TestWebCreateTaskValidation(t *testing.T) {
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{createErr: service.ErrInvalidTaskTitle}
	r := newWebTestEngine(t, svc, tasks, false)
	w := doWebPostForm(t, r, "/tasks/new", url.Values{
		"title":  {"   "},
		"status": {"todo"},
	}, "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	// The submitted status is kept, so the user does not lose the form.
	if !strings.Contains(w.Body.String(), "todo") {
		t.Fatalf("create validation: want form kept, got %s", w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "title is required") {
		t.Fatalf("create validation: want title error, got %s", w.Body.String())
	}
}

func TestWebCreateTaskBadAssignee(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, false)
	w := doWebPostForm(t, r, "/tasks/new", url.Values{
		"title":       {"Write the API"},
		"status":      {"todo"},
		"assignee_id": {"not-a-uuid"},
	}, "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "Assignee must be a user id") {
		t.Fatalf("want assignee error, got %s", w.Body.String())
	}
}

func TestWebStaticCSS(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, false)
	w := doWebGet(t, r, "/static/style.css", "")
	if w.Code != http.StatusOK {
		t.Fatalf("css: want 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Fatalf("css: want CSS content type, got %q", ct)
	}
}
