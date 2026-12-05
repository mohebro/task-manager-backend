// Web tests (Hamdast style): httptest through an engine wired
// like router.New, with the fake auth and task services. The
// router tests prove the real router serves these pages; these
// tests prove the pages behave.
package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// newWebTestEngine wires the web routes (login, list, create,
// static CSS) around fakes. The stub token always parses to
// testOwnerID when parseErr is nil, like the good-token case in
// the auth middleware tests.
func newWebTestEngine(t *testing.T, authSvc *fakeAuthService, taskSvc *fakeTaskService, users *fakeUserRepo, dev bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewWebHandler(authSvc, taskSvc, users, discardLogger(), dev, time.Hour)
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
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	if !strings.Contains(cookie, "SameSite=Lax") {
		t.Fatalf("login cookie must be SameSite=Lax, got %q", cookie)
	}
	// The test engine signs with a 1h TTL, so Max-Age must be
	// 3600: if main.go ever passes the wrong TTL, this catches it.
	if !strings.Contains(cookie, "Max-Age=3600") {
		t.Fatalf("login cookie Max-Age must be 3600 (the token TTL), got %q", cookie)
	}
	// The test engine runs in production mode (dev=false), so the
	// cookie must be Secure.
	if !strings.Contains(cookie, "Secure") {
		t.Fatalf("login cookie must be Secure in production, got %q", cookie)
	}
	// The form values must reach the service, not just any login.
	if svc.lastLoginInput.Email != "mohsen@example.com" || svc.lastLoginInput.Password != "password123" {
		t.Fatalf("login must pass the form email/password to the service, got %+v", svc.lastLoginInput)
	}
	if strings.Contains(cookie, "tok-456") && strings.Contains(w.Body.String(), "tok-456") {
		t.Fatal("login page body must not contain the token")
	}
}

func TestWebLoginCookieNotSecureInDev(t *testing.T) {
	// In dev the app runs over plain HTTP, so the cookie must not
	// be Secure — a Secure cookie would never reach the browser.
	svc := &fakeAuthService{loginUser: testUser(), loginToken: "tok-456"}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, true)
	w := doWebPostForm(t, r, "/login", url.Values{
		"email":    {"mohsen@example.com"},
		"password": {"password123"},
	}, "")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if cookie := w.Header().Get("Set-Cookie"); strings.Contains(cookie, "Secure") {
		t.Fatalf("login cookie must not be Secure in dev, got %q", cookie)
	}
}

func TestWebLoginBadCredentials(t *testing.T) {
	svc := &fakeAuthService{loginErr: service.ErrInvalidCredentials}
	r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	if !strings.Contains(cookie, "SameSite=Lax") {
		t.Fatalf("cleared login cookie must be SameSite=Lax, got %q", cookie)
	}
	if !strings.Contains(cookie, "Secure") {
		t.Fatalf("cleared login cookie must be Secure in production, got %q", cookie)
	}
}

func TestWebListWithoutCookieRedirectsToLogin(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/", "bad-token")
	if w.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want 303 (body %s)", w.Code, w.Body.String())
	}
	if loc := w.Header().Get("Location"); loc != "/login" {
		t.Fatalf("location = %q, want /login", loc)
	}
}

func TestWebListRendersTasks(t *testing.T) {
	// Six tasks: the fake paginates honestly, so offset 5 still
	// has to yield the last one (testTask) for the body checks.
	tasks := testTasks(5)
	tasks = append(tasks, testTask())
	svc := &fakeAuthService{parseID: testOwnerID}
	fakeTasks := &fakeTaskService{listTasks: tasks}
	r := newWebTestEngine(t, svc, fakeTasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	if fakeTasks.lastOwner != testOwnerID {
		t.Fatalf("owner = %v, want %v", fakeTasks.lastOwner, testOwnerID)
	}
	if fakeTasks.lastListOpts.Status != "backlog" || fakeTasks.lastListOpts.Limit != 10 || fakeTasks.lastListOpts.Offset != 5 {
		t.Fatalf("opts = %+v, want status backlog limit 10 offset 5", fakeTasks.lastListOpts)
	}
}

func TestWebListAssigneeDropdown(t *testing.T) {
	ali := &model.User{
		ID:        uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		Name:      "Ali",
		Email:     "ali@test.local",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	sara := &model.User{
		ID:        uuid.MustParse("44444444-4444-4444-4444-444444444444"),
		Name:      "Sara",
		Email:     "sara@test.local",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	users := &fakeUserRepo{byID: map[uuid.UUID]*model.User{ali.ID: ali, sara.ID: sara}}
	svc := &fakeAuthService{parseID: testOwnerID}

	t.Run("list page shows a select with one option per user", func(t *testing.T) {
		r := newWebTestEngine(t, svc, &fakeTaskService{}, users, false)
		w := doWebGet(t, r, "/", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		for _, want := range []string{
			`<select name="assignee_id">`,
			`<option value="" selected>Unassigned</option>`,
			`<option value="33333333-3333-3333-3333-333333333333" >Ali (ali@test.local)</option>`,
			`<option value="44444444-4444-4444-4444-444444444444" >Sara (sara@test.local)</option>`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("list: want body to contain %q, got %s", want, body)
			}
		}
		if strings.Contains(body, `type="text" name="assignee_id"`) {
			t.Fatalf("assignee must be a select now, not a text input: %s", body)
		}
	})

	t.Run("failed submit keeps the chosen assignee selected", func(t *testing.T) {
		tasks := &fakeTaskService{createErr: service.ErrInvalidTaskTitle}
		r := newWebTestEngine(t, svc, tasks, users, false)
		w := doWebPostForm(t, r, "/tasks/new", url.Values{
			"title":       {"   "},
			"status":      {"todo"},
			"assignee_id": {"44444444-4444-4444-4444-444444444444"},
		}, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, `<option value="44444444-4444-4444-4444-444444444444" selected>Sara (sara@test.local)</option>`) {
			t.Fatalf("want sara selected after failed submit, got %s", body)
		}
		if strings.Contains(body, `<option value="" selected>Unassigned</option>`) {
			t.Fatalf("Unassigned must not be selected when sara was chosen, got %s", body)
		}
	})

	t.Run("users load error still renders the task list", func(t *testing.T) {
		// A broken dropdown must not take the whole page
		// down: the tasks render, the dropdown degrades
		// to Unassigned only.
		tasks := &fakeTaskService{listTasks: []*model.Task{testTask()}}
		usersErr := &fakeUserRepo{byID: map[uuid.UUID]*model.User{ali.ID: ali}, listErr: errBoom}
		r := newWebTestEngine(t, svc, tasks, usersErr, false)
		w := doWebGet(t, r, "/", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		for _, want := range []string{
			"Write the API",
			`<select name="assignee_id">`,
			`<option value="" selected>Unassigned</option>`,
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("list: want body to contain %q, got %s", want, body)
			}
		}
		if strings.Contains(body, "Ali (ali@test.local)") {
			t.Fatalf("users failed to load, so no user option must appear, got %s", body)
		}
	})
}

// testTasks builds n tasks with distinct titles, for pagination tests.
func testTasks(n int) []*model.Task {
	tasks := make([]*model.Task, 0, n)
	for i := 1; i <= n; i++ {
		task := testTask()
		task.ID = uuid.MustParse(fmt.Sprintf("22222222-2222-2222-2222-2222222222%02d", i))
		task.Title = fmt.Sprintf("Task %d", i)
		tasks = append(tasks, task)
	}
	return tasks
}

func TestWebListEscapesTaskTitles(t *testing.T) {
	// A task title is user input: it must come out escaped, never
	// as live HTML. html/template escapes it, and this test locks
	// that in — if anyone renders with template.HTML, it fails.
	malicious := testTask()
	malicious.Title = `<script>alert(1)</script>`
	malicious.Description = `<img src=x onerror=alert(2)>`
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{listTasks: []*model.Task{malicious}}
	r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if strings.Contains(body, "<script>") || strings.Contains(body, "<img") {
		t.Fatalf("task title/description must be escaped, got %s", body)
	}
	if !strings.Contains(body, "&lt;script&gt;") || !strings.Contains(body, "&lt;img") {
		t.Fatalf("want escaped title/description, got %s", body)
	}
}

func TestWebListHasNext(t *testing.T) {
	svc := &fakeAuthService{parseID: testOwnerID}

	t.Run("exactly full page has no next link", func(t *testing.T) {
		// Two tasks, limit 2: the page is exactly full, but there
		// is no next page — the probe (limit 1, offset 2) proves it.
		tasks := &fakeTaskService{listTasks: testTasks(2)}
		r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
		w := doWebGet(t, r, "/?limit=2", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		if strings.Contains(w.Body.String(), "Next →") {
			t.Fatalf("exactly full page must not link a next page, got %s", w.Body.String())
		}
		if len(tasks.listCalls) != 2 {
			t.Fatalf("want 2 list calls (page + probe), got %+v", tasks.listCalls)
		}
		if probe := tasks.listCalls[1]; probe.Limit != 1 || probe.Offset != 2 {
			t.Fatalf("probe = %+v, want limit 1 offset 2", probe)
		}
	})

	t.Run("page with more behind it links next", func(t *testing.T) {
		tasks := &fakeTaskService{listTasks: testTasks(3)}
		r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
		w := doWebGet(t, r, "/?limit=2", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "Next →") {
			t.Fatalf("want next link, got %s", w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "offset=2") {
			t.Fatalf("want next link to offset 2, got %s", w.Body.String())
		}
	})
}

func TestWebListEmpty(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/", "good-token")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "No tasks yet") {
		t.Fatalf("want empty message, got %s", w.Body.String())
	}
}

func TestWebErrorPageNavFollowsLoginState(t *testing.T) {
	t.Run("logged-in user sees Log out on the error page", func(t *testing.T) {
		svc := &fakeAuthService{parseID: testOwnerID}
		tasks := &fakeTaskService{listErr: errBoom}
		r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
		w := doWebGet(t, r, "/", "good-token")
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500 (body %s)", w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "Log out") {
			t.Fatalf("logged-in error page must offer Log out, got %s", w.Body.String())
		}
	})

	t.Run("logged-out user sees Log in on the error page", func(t *testing.T) {
		svc := &fakeAuthService{loginErr: errBoom}
		r := newWebTestEngine(t, svc, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
		w := doWebPostForm(t, r, "/login", url.Values{
			"email":    {"mohsen@example.com"},
			"password": {"password123"},
		}, "")
		if w.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want 500 (body %s)", w.Code, w.Body.String())
		}
		body := w.Body.String()
		if !strings.Contains(body, "Log in") {
			t.Fatalf("logged-out error page must offer Log in, got %s", body)
		}
		if strings.Contains(body, "Log out") {
			t.Fatalf("logged-out error page must not offer Log out, got %s", body)
		}
	})
}

func TestWebListInvalidStatus(t *testing.T) {
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{listErr: service.ErrInvalidTaskStatus}
	r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/?status=blocked", "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "status must be") {
		t.Fatalf("want status error, got %s", w.Body.String())
	}
}

func TestWebListBadLimit(t *testing.T) {
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/?limit=abc", "good-token")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "invalid limit") {
		t.Fatalf("want limit error, got %s", w.Body.String())
	}
	// The error page is rendered for a logged-in user here.
	if !strings.Contains(w.Body.String(), "Log out") {
		t.Fatalf("logged-in error page must offer Log out, got %s", w.Body.String())
	}
}

func TestWebCreateTaskForm(t *testing.T) {
	task := testTask()
	assigneeID := "33333333-3333-3333-3333-333333333333"
	svc := &fakeAuthService{parseID: testOwnerID}
	tasks := &fakeTaskService{createTask: task}
	r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, svc, tasks, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, &fakeAuthService{parseID: testOwnerID}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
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
	r := newWebTestEngine(t, &fakeAuthService{}, &fakeTaskService{}, &fakeUserRepo{byID: map[uuid.UUID]*model.User{}}, false)
	w := doWebGet(t, r, "/static/style.css", "")
	if w.Code != http.StatusOK {
		t.Fatalf("css: want 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/css") {
		t.Fatalf("css: want CSS content type, got %q", ct)
	}
}
