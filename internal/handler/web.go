// Web handlers: server-rendered pages (Go templates) on the same
// service, Hamdast style. Plain HTML forms, no JavaScript: the login
// page and the tasks list work from the browser alone.
// The API routes stay exactly as they are (Bearer header, JSON);
// the web pages use the same services, protected by a cookie: on
// login the JWT is set in the HttpOnly task_manager_token cookie,
// and CookieAuthMiddleware reads the token from that cookie.
package handler

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/mohebro/task-manager-backend/internal/model"
	"github.com/mohebro/task-manager-backend/internal/repository"
	"github.com/mohebro/task-manager-backend/internal/service"
)

//go:embed templates/*.html
var webTemplateFS embed.FS

//go:embed static/*
var webStaticFS embed.FS

// webPages lists the page templates, each rendered inside base.html.
var webPages = []string{"login", "tasks", "error"}

func loadWebTemplates() map[string]*template.Template {
	funcs := template.FuncMap{"formatTime": formatWebTime}
	out := make(map[string]*template.Template, len(webPages))
	for _, p := range webPages {
		out[p] = template.Must(template.New("base").Funcs(funcs).ParseFS(webTemplateFS, "templates/base.html", "templates/"+p+".html"))
	}
	return out
}

// formatWebTime renders a time as YYYY-MM-DD HH:MM.
func formatWebTime(t time.Time) string {
	return t.Format("2006-01-02 15:04")
}

// userLister is the only user read the web pages need: the
// assignee dropdown. A small local interface, like authService
// and taskService, instead of the whole UserRepository.
type userLister interface {
	List(ctx context.Context) ([]*model.User, error)
}

// WebHandler serves the server-rendered pages. It reuses the same
// auth and task services as the JSON API, so a web login and an API
// login sign the same token and list the same tasks. The user
// lister feeds the assignee dropdown on the task list page.
type WebHandler struct {
	auth  authService
	tasks taskService
	users userLister
	// dev is true only when APP_ENV=dev. It decides whether a 500
	// returns the exact error to the client. Never log or return
	// passwords or tokens; the error here never contains them.
	dev    bool
	logger *slog.Logger
	// jwtTTL is how long the login cookie lives: the same TTL the
	// auth service signs the token with, so the cookie and the
	// token expire together.
	jwtTTL    time.Duration
	templates map[string]*template.Template
}

func NewWebHandler(auth authService, tasks taskService, users userLister, logger *slog.Logger, dev bool, jwtTTL time.Duration) *WebHandler {
	return &WebHandler{auth: auth, tasks: tasks, users: users, logger: logger, dev: dev, jwtTTL: jwtTTL, templates: loadWebTemplates()}
}

func (h *WebHandler) render(c *gin.Context, page string, status int, data any) {
	c.Status(status)
	c.Header("Content-Type", "text/html; charset=utf-8")
	if err := h.templates[page].ExecuteTemplate(c.Writer, "base", data); err != nil {
		h.logger.Error("render template", "page", page, "error", err.Error())
		c.String(http.StatusInternalServerError, "internal error")
	}
}

// webFailure maps a service error to an HTTP status and a user-facing
// message. Server errors are logged with full context; the client
// gets only a generic message, exact details only when APP_ENV=dev.
func (h *WebHandler) webFailure(c *gin.Context, err error) (int, string) {
	switch {
	case errors.Is(err, repository.ErrTaskNotFound):
		return http.StatusNotFound, "task not found"
	case errors.Is(err, service.ErrInvalidTaskTitle),
		errors.Is(err, service.ErrInvalidTaskStatus),
		errors.Is(err, service.ErrAssigneeNotFound),
		errors.Is(err, service.ErrNothingToUpdate),
		errors.Is(err, service.ErrConflictingAssignee),
		errors.Is(err, service.ErrInvalidPagination):
		return http.StatusBadRequest, err.Error()
	case errors.Is(err, service.ErrInvalidCredentials):
		return http.StatusUnauthorized, err.Error()
	default:
		requestID, _ := RequestIDFromContext(c)
		h.logger.Error("internal error",
			"request_id", requestID,
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"error", err.Error(),
		)
		if h.dev {
			return http.StatusInternalServerError, err.Error()
		}
		return http.StatusInternalServerError, "internal server error"
	}
}

type errorData struct {
	LoggedIn bool
	Message  string
}

func (h *WebHandler) renderError(c *gin.Context, err error) {
	status, msg := h.webFailure(c, err)
	// The error page shares the base nav: a logged-in user must see
	// "Log out", not "Log in". The cookie middleware puts the user
	// id in the context, so its presence is the logged-in state.
	_, loggedIn := UserIDFromContext(c)
	h.render(c, "error", status, errorData{LoggedIn: loggedIn, Message: msg})
}

type loginData struct {
	LoggedIn bool
	Error    string
	Email    string
}

// ShowLogin renders the login page. A visitor who already holds a
// valid login cookie goes straight to the task list.
func (h *WebHandler) ShowLogin(c *gin.Context) {
	if token, err := c.Cookie(webTokenCookie); err == nil && token != "" {
		if _, err := h.auth.ParseToken(token); err == nil {
			c.Redirect(http.StatusSeeOther, "/")
			return
		}
	}
	h.render(c, "login", http.StatusOK, loginData{})
}

// DoLogin signs the user in through the same auth service as the
// JSON login, and sets the JWT in the HttpOnly task_manager_token
// cookie. A wrong email or password re-renders the login page with
// a 401 and sets no cookie — without saying which one was wrong,
// the same answer the JSON login gives.
func (h *WebHandler) DoLogin(c *gin.Context) {
	email := strings.TrimSpace(c.PostForm("email"))
	form := loginData{Email: email}
	_, token, err := h.auth.Login(c.Request.Context(), model.LoginInput{
		Email:    email,
		Password: c.PostForm("password"),
	})
	if err != nil {
		if errors.Is(err, service.ErrInvalidCredentials) {
			form.Error = "Invalid email or password."
			h.render(c, "login", http.StatusUnauthorized, form)
			return
		}
		h.renderError(c, err)
		return
	}
	// HttpOnly so page JavaScript cannot read the token. The cookie
	// lives as long as the token it carries, so the two expire
	// together. SameSite=Lax is the app-owned CSRF defence: a
	// cross-site POST cannot carry this cookie. Secure follows the
	// environment, not memory: in production (APP_ENV unset or
	// anything but dev) the cookie is Secure, so it only travels
	// over HTTPS; in dev it stays off, because local dev runs over
	// plain HTTP. gin's SetCookie cannot set SameSite, so the
	// cookie is written with net/http directly.
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     webTokenCookie,
		Value:    token,
		MaxAge:   int(h.jwtTTL.Seconds()),
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !h.dev,
	})
	c.Redirect(http.StatusSeeOther, "/")
}

// DoLogout clears the login cookie and sends the browser back to
// the login page. The clearing cookie carries the same SameSite
// and Secure as the login cookie, or a Secure cookie would survive
// the clear.
func (h *WebHandler) DoLogout(c *gin.Context) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     webTokenCookie,
		Value:    "",
		MaxAge:   -1,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   !h.dev,
	})
	c.Redirect(http.StatusSeeOther, "/login")
}

// userOption is one assignee-dropdown option: the user id as the
// form value, "Name (email)" as the label. Plain strings, so the
// template never has to call methods on a UUID.
type userOption struct {
	ID    string
	Label string
}

type tasksData struct {
	LoggedIn bool
	Tasks    []*model.Task
	Statuses []string
	Status   string // active filter, "" = all
	Limit    int
	Offset   int
	HasPrev  bool
	HasNext  bool
	PrevOff  int
	NextOff  int
	Error    string
	// Users feeds the assignee dropdown: one option per user.
	// Empty means no users to pick from.
	Users []userOption
	// Create form, kept raw so a failed submit does not lose it.
	FormTitle    string
	FormStatus   string
	FormAssignee string
}

// ListTasksPage renders the caller's tasks, oldest first, with the
// same ?status= filter and ?limit=&offset= pagination as GET /tasks.
func (h *WebHandler) ListTasksPage(c *gin.Context) {
	ownerID, ok := UserIDFromContext(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	h.renderTaskList(c, ownerID, tasksData{LoggedIn: true}, http.StatusOK)
}

// renderTaskList lists the owner's tasks with the ?status=, ?limit=
// and ?offset= from the request, and renders the list page. A bad
// query value is a 400 error page; a service error is the error page
// with the mapped status.
func (h *WebHandler) renderTaskList(c *gin.Context, ownerID uuid.UUID, data tasksData, status int) {
	opts, err := parseListOptions(c)
	if err != nil {
		h.render(c, "error", http.StatusBadRequest, errorData{LoggedIn: data.LoggedIn, Message: err.Error()})
		return
	}
	tasks, err := h.tasks.List(c.Request.Context(), ownerID, opts)
	if err != nil {
		h.renderError(c, err)
		return
	}
	users, err := h.users.List(c.Request.Context())
	if err != nil {
		// The task list itself loaded fine; a broken
		// dropdown must not take the whole page down.
		// Log it and render with no user options
		// (Unassigned only) instead of a 500.
		h.logger.Error("load users for assignee dropdown", "error", err.Error())
		users = nil
	}
	data.Users = make([]userOption, 0, len(users))
	for _, user := range users {
		pub := user.Public()
		data.Users = append(data.Users, userOption{ID: pub.ID.String(), Label: pub.Name + " (" + pub.Email + ")"})
	}
	limit := opts.Limit
	if limit == 0 {
		limit = model.DefaultListLimit
	}
	if data.FormStatus == "" {
		data.FormStatus = model.StatusBacklog
	}
	data.Tasks = tasks
	data.Statuses = []string{
		model.StatusBacklog, model.StatusTodo, model.StatusDoing,
		model.StatusReview, model.StatusDone,
	}
	data.Status = opts.Status
	data.Limit = limit
	data.Offset = opts.Offset
	data.HasPrev = opts.Offset > 0
	// HasNext is true only when a next page really exists. A page
	// that is exactly full (len == limit) proves nothing on its
	// own, so probe one row past it; the probe is a read-only hint
	// and a failed probe means "no next page", not a broken list.
	data.HasNext = false
	if len(tasks) == limit {
		if next, err := h.tasks.List(c.Request.Context(), ownerID, model.ListOptions{Status: opts.Status, Limit: 1, Offset: opts.Offset + limit}); err == nil && len(next) > 0 {
			data.HasNext = true
		}
	}
	data.PrevOff = max(opts.Offset-limit, 0)
	data.NextOff = opts.Offset + limit
	h.render(c, "tasks", status, data)
}

// CreateTaskForm creates a task from the form on the list page
// (title + status, assignee optional) and redirects back to the
// list. A validation error re-renders the list with the error and
// the submitted values kept.
func (h *WebHandler) CreateTaskForm(c *gin.Context) {
	ownerID, ok := UserIDFromContext(c)
	if !ok {
		c.Redirect(http.StatusSeeOther, "/login")
		return
	}
	form := tasksData{
		LoggedIn:     true,
		FormTitle:    strings.TrimSpace(c.PostForm("title")),
		FormStatus:   strings.TrimSpace(c.PostForm("status")),
		FormAssignee: strings.TrimSpace(c.PostForm("assignee_id")),
	}
	fail := func(msg string, status int) {
		form.Error = msg
		h.renderTaskList(c, ownerID, form, status)
	}
	var assigneeID *uuid.UUID
	if form.FormAssignee != "" {
		id, err := uuid.Parse(form.FormAssignee)
		if err != nil {
			fail("Assignee must be a user id.", http.StatusBadRequest)
			return
		}
		assigneeID = &id
	}
	_, err := h.tasks.Create(c.Request.Context(), ownerID, model.CreateTaskInput{
		Title:      form.FormTitle,
		Status:     form.FormStatus,
		AssigneeID: assigneeID,
	})
	if err != nil {
		status, msg := h.webFailure(c, err)
		if status == http.StatusBadRequest {
			fail(msg, status)
			return
		}
		h.renderError(c, err)
		return
	}
	c.Redirect(http.StatusSeeOther, "/")
}

// RegisterRoutes wires the web pages into the engine. /login and
// /logout are public; / and /tasks/new need the login cookie, and
// send a browser without (or with a bad) cookie to /login.
func (h *WebHandler) RegisterRoutes(r *gin.Engine) {
	staticSub, err := fs.Sub(webStaticFS, "static")
	if err != nil {
		panic(err)
	}
	r.StaticFS("/static", http.FS(staticSub))
	r.GET("/login", h.ShowLogin)
	r.POST("/login", h.DoLogin)
	r.POST("/logout", h.DoLogout)
	cookieAuth := CookieAuthMiddleware(h.auth.ParseToken)
	r.GET("/", cookieAuth, h.ListTasksPage)
	r.POST("/tasks/new", cookieAuth, h.CreateTaskForm)
}
