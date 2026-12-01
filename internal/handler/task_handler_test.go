package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/service"
)

// fakeTaskService is a controllable taskService: each test sets what
// Create/Get/List/Update/Delete return, so handler tests need no
// database. It records the last owner id it was called with, and
// the last list options, so pagination tests can prove the handler
// passed limit/offset through.
type fakeTaskService struct {
	createTask   *model.Task
	createErr    error
	createInput  model.CreateTaskInput
	getTask      *model.Task
	getErr       error
	listTasks    []*model.Task
	listErr      error
	listCalls    []model.ListOptions
	updateTask   *model.Task
	updateErr    error
	deleteErr    error
	lastOwner    uuid.UUID
	lastListOpts model.ListOptions
}

func (f *fakeTaskService) Create(_ context.Context, ownerID uuid.UUID, input model.CreateTaskInput) (*model.Task, error) {
	f.lastOwner = ownerID
	f.createInput = input
	return f.createTask, f.createErr
}

func (f *fakeTaskService) Get(_ context.Context, ownerID, _ uuid.UUID) (*model.Task, error) {
	f.lastOwner = ownerID
	return f.getTask, f.getErr
}

func (f *fakeTaskService) List(_ context.Context, ownerID uuid.UUID, opts model.ListOptions) ([]*model.Task, error) {
	f.lastOwner = ownerID
	f.lastListOpts = opts
	f.listCalls = append(f.listCalls, opts)
	if f.listErr != nil {
		return nil, f.listErr
	}
	// Paginate like the real repository: offset skips rows, limit
	// caps the page. A non-positive limit means "no explicit cap",
	// the way the handler's zero limit reaches the service.
	tasks := f.listTasks
	if opts.Offset < 0 {
		opts.Offset = 0
	}
	if opts.Offset >= len(tasks) {
		return []*model.Task{}, nil
	}
	tasks = tasks[opts.Offset:]
	if opts.Limit > 0 && len(tasks) > opts.Limit {
		tasks = tasks[:opts.Limit]
	}
	return tasks, nil
}

func (f *fakeTaskService) Update(_ context.Context, ownerID, _ uuid.UUID, _ model.UpdateTaskInput) (*model.Task, error) {
	f.lastOwner = ownerID
	return f.updateTask, f.updateErr
}

func (f *fakeTaskService) Delete(_ context.Context, ownerID, _ uuid.UUID) error {
	f.lastOwner = ownerID
	return f.deleteErr
}

var testOwnerID = uuid.MustParse("11111111-1111-1111-1111-111111111111")

func testTask() *model.Task {
	return &model.Task{
		ID:      uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		OwnerID: testOwnerID,
		Title:   "Write the API",
		Status:  model.StatusBacklog,
	}
}

// newTaskTestEngine wires the real tasks routes (RequestLogger +
// AuthMiddleware + handler) around a fake service. The stub token
// always parses to testOwnerID, like the good-token case in the
// auth middleware tests.
func newTaskTestEngine(t *testing.T, svc *fakeTaskService, dev bool) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	h := NewTaskHandler(svc, discardLogger(), dev)
	r := gin.New()
	r.Use(RequestLogger(discardLogger()))
	tasks := r.Group("/tasks", AuthMiddleware(func(_ string) (uuid.UUID, error) {
		return testOwnerID, nil
	}))
	tasks.POST("", h.CreateTask)
	tasks.GET("", h.ListTasks)
	tasks.GET("/:id", h.GetTask)
	tasks.PATCH("/:id", h.UpdateTask)
	tasks.DELETE("/:id", h.DeleteTask)
	return r
}

func TestCreateTask(t *testing.T) {
	task := testTask()

	t.Run("success returns 201 with the task", func(t *testing.T) {
		svc := &fakeTaskService{createTask: task}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPost, "/tasks", `{"title":"Write the API"}`, "good-token")
		if w.Code != http.StatusCreated {
			t.Fatalf("status = %d, want 201 (body %s)", w.Code, w.Body.String())
		}
		var got model.Task
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.ID != task.ID || got.Title != task.Title {
			t.Fatalf("unexpected body: %+v", got)
		}
		if svc.lastOwner != testOwnerID {
			t.Fatalf("owner = %v, want %v", svc.lastOwner, testOwnerID)
		}
	})

	t.Run("invalid title returns 400", func(t *testing.T) {
		svc := &fakeTaskService{createErr: service.ErrInvalidTaskTitle}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPost, "/tasks", `{"title":"   "}`, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("unknown assignee returns 400", func(t *testing.T) {
		svc := &fakeTaskService{createErr: service.ErrAssigneeNotFound}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPost, "/tasks", `{"title":"x","assignee_id":"33333333-3333-3333-3333-333333333333"}`, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("no token returns 401", func(t *testing.T) {
		svc := &fakeTaskService{createTask: task}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPost, "/tasks", `{"title":"Write the API"}`, "")
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401 (body %s)", w.Code, w.Body.String())
		}
	})
}

func TestListAndGetTask(t *testing.T) {
	task := testTask()

	t.Run("list returns 200 with tasks", func(t *testing.T) {
		svc := &fakeTaskService{listTasks: []*model.Task{task}}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?status=backlog", "", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		var got []*model.Task
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(got) != 1 || got[0].ID != task.ID {
			t.Fatalf("unexpected body: %+v", got)
		}
	})

	t.Run("invalid status filter returns 400", func(t *testing.T) {
		svc := &fakeTaskService{listErr: service.ErrInvalidTaskStatus}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?status=blocked", "", "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("pagination passes limit and offset through", func(t *testing.T) {
		svc := &fakeTaskService{listTasks: []*model.Task{task}}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?limit=10&offset=5", "", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		if svc.lastListOpts.Limit != 10 || svc.lastListOpts.Offset != 5 {
			t.Fatalf("opts = %+v, want limit 10 offset 5", svc.lastListOpts)
		}
	})

	t.Run("non-numeric limit returns 400", func(t *testing.T) {
		svc := &fakeTaskService{listTasks: []*model.Task{task}}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?limit=abc", "", "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("limit over max returns 400", func(t *testing.T) {
		svc := &fakeTaskService{listErr: service.ErrInvalidPagination}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?limit=101", "", "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("negative offset returns 400", func(t *testing.T) {
		svc := &fakeTaskService{listErr: service.ErrInvalidPagination}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks?offset=-1", "", "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("get returns 200", func(t *testing.T) {
		svc := &fakeTaskService{getTask: task}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks/22222222-2222-2222-2222-222222222222", "", "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("get unknown returns 404", func(t *testing.T) {
		svc := &fakeTaskService{getErr: repository.ErrTaskNotFound}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks/22222222-2222-2222-2222-222222222222", "", "good-token")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("bad task id returns 400", func(t *testing.T) {
		svc := &fakeTaskService{getTask: task}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodGet, "/tasks/not-a-uuid", "", "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})
}

func TestUpdateAndDeleteTask(t *testing.T) {
	task := testTask()

	t.Run("update returns 200", func(t *testing.T) {
		updated := *task
		updated.Status = model.StatusDoing
		svc := &fakeTaskService{updateTask: &updated}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPatch, "/tasks/22222222-2222-2222-2222-222222222222", `{"status":"doing"}`, "good-token")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body %s)", w.Code, w.Body.String())
		}
		var got model.Task
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if got.Status != model.StatusDoing {
			t.Fatalf("status = %q, want doing", got.Status)
		}
	})

	t.Run("update with bad status returns 400", func(t *testing.T) {
		svc := &fakeTaskService{updateErr: service.ErrInvalidTaskStatus}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPatch, "/tasks/22222222-2222-2222-2222-222222222222", `{"status":"blocked"}`, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("update with clear and assignee returns 400", func(t *testing.T) {
		svc := &fakeTaskService{updateErr: service.ErrConflictingAssignee}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPatch, "/tasks/22222222-2222-2222-2222-222222222222", `{"clear_assignee":true,"assignee_id":"33333333-3333-3333-3333-333333333333"}`, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("update with empty body returns 400", func(t *testing.T) {
		svc := &fakeTaskService{updateErr: service.ErrNothingToUpdate}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodPatch, "/tasks/22222222-2222-2222-2222-222222222222", `{}`, "good-token")
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body %s)", w.Code, w.Body.String())
		}
	})

	t.Run("delete returns 204 with no body", func(t *testing.T) {
		svc := &fakeTaskService{}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodDelete, "/tasks/22222222-2222-2222-2222-222222222222", "", "good-token")
		if w.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want 204 (body %s)", w.Code, w.Body.String())
		}
		if w.Body.Len() != 0 {
			t.Fatalf("body should be empty, got %q", w.Body.String())
		}
	})

	t.Run("delete unknown returns 404", func(t *testing.T) {
		svc := &fakeTaskService{deleteErr: repository.ErrTaskNotFound}
		r := newTaskTestEngine(t, svc, false)
		w := doRequest(t, r, http.MethodDelete, "/tasks/22222222-2222-2222-2222-222222222222", "", "good-token")
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body %s)", w.Code, w.Body.String())
		}
	})
}

func TestTaskInternalErrorHidesDetailInProdShowsItInDev(t *testing.T) {
	// Same shape as the auth handler test: an unexpected service
	// error is a 500, and only dev sees the exact error.
	for _, dev := range []bool{false, true} {
		t.Run(map[bool]string{false: "prod", true: "dev"}[dev], func(t *testing.T) {
			svc := &fakeTaskService{createErr: errBoom}
			r := newTaskTestEngine(t, svc, dev)
			w := doRequest(t, r, http.MethodPost, "/tasks", `{"title":"Write the API"}`, "good-token")
			if w.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500 (body %s)", w.Code, w.Body.String())
			}
			body := w.Body.String()
			if !strings.Contains(body, "request_id") {
				t.Fatalf("body has no request_id: %s", body)
			}
			if dev && !strings.Contains(body, "db exploded") {
				t.Fatalf("dev should show the exact error: %s", body)
			}
			if !dev && strings.Contains(body, "db exploded") {
				t.Fatalf("prod must not leak the exact error: %s", body)
			}
		})
	}
}
