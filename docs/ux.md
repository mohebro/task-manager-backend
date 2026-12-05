# Task Manager — UX design for stage 2 (TM-001 web + TM-004 iOS)

Text-only Markdown spec. It says what each screen must be, what the user
can do there, and what happens after each action. It is a **design**, not
a description of the as-built app: where the built app differs, the gap
is named in §6.

Scope (TM-006): task detail page, edit, delete, and assignee selection —
for web stage 2 (TM-001) and iOS stage 2 (TM-004), kept consistent with
each other. This spec is the prerequisite for TM-001: Kian builds from it.

Basis (as built on master, checked 2026-12-05):

- Backend API: `POST /tasks`, `GET /tasks`, `GET /tasks/:id`,
  `PATCH /tasks/:id`, `DELETE /tasks/:id`, `GET /users` — all Bearer
  auth, all owner-scoped. `PATCH` changes only the fields sent;
  `clear_assignee: true` removes the assignee; an empty PATCH body is a
  400 ("nothing to update"); `clear_assignee` together with
  `assignee_id` is a 400. `DELETE` returns 204, no body. A task that
  belongs to another owner answers 404, exactly as if it did not exist.
- Web stage 1 (PR #11, merged): login page + tasks list + create form,
  server-rendered Go templates, plain HTML forms, JWT in the HttpOnly
  `task_manager_token` cookie (`SameSite=Lax`, the app-owned CSRF
  defence). List: oldest first, `?status=` filter, `?limit=&offset=`
  pagination (default 50), create form on the list page (Title,
  Status, Assignee dropdown "Name (email)"), error banner re-renders
  the list with the entered values kept. No description field in the
  create form; the list shows title, status, created time, and the
  description paragraph when present. No assignee shown in list rows.
- iOS stage 1 (PR #1, merged `c5ddc59`): SwiftUI login (JWT in
  Keychain), tasks list with status filter and "Load more" pagination
  (page size 20), create task as a sheet. List rows show title, status
  capsule, "Assignee: " + first 8 chars of the UUID when assigned, and
  the created date. Create form: Title, Status picker, assignee as a
  "User UUID" text field (a picker comes later), no description field.
  401 signs the user out; other errors show a red banner.

Language is English everywhere: the app is English (`<html lang="en">`,
all labels English), so all labels in this spec are the English strings
the user sees.

## 1. Shared model — the same on web and iOS

A task has: title (required, never empty), description (optional, may
be empty), status (one of five), assignee (one user, or nobody), created
time, updated time. The owner is the user who created it; every
operation is scoped to the owner.

Statuses, in the order a task moves through them (Hamdast model):

| Value | Display name |
| --- | --- |
| `backlog` | Backlog |
| `todo` | To Do |
| `doing` | Doing |
| `review` | Review |
| `done` | Done |

- **Assignee is always a name, never a bare UUID.** Wherever a person is
  shown — detail page, edit form, picker — the label is "Name (email)",
  resolved through `GET /users`. The one exception is the iOS list row,
  which still shows the UUID prefix; fixing that is TM-010, not stage 2.
- **Another owner's task does not exist.** Opening, editing, or
  deleting a task that belongs to someone else answers 404 and shows
  "Task not found" — never the task, never a hint that it exists.
- **Timestamps:** web shows `YYYY-MM-DD HH:MM`; iOS shows the date in
  the same style as the list (`.date`).
- **Errors:** 401 (bad or missing login) signs the user out on iOS and
  redirects to `/login` on web. 400 shows the server's message with the
  entered values kept. 404 shows "Task not found". 500 shows the generic
  error page (web) or a red banner (iOS) — never internals.

## 2. Principles — shared by both platforms

- **Detail is the hub.** List → detail → edit / delete. Edit and delete
  never live on the list; they hang off the detail screen.
- **Same fields, same labels, same order, on both platforms.** Title,
  Description, Status, Assignee — in that order — wherever a task is
  shown or edited. A user who learns one platform knows the other.
- **Confirm before delete.** Deleting is destructive and has no undo.
  Both platforms ask first; the button that does it is red and says
  Delete, and Cancel is always next to it.
- **No silent loss.** A validation error re-renders the form with the
  entered values kept, on both platforms. Leaving a form (Cancel, Back)
  loses nothing that was saved — only unsaved typing.
- **One screen, one main job.** Detail shows; edit changes; delete
  asks and removes. No screen does two of those.

## 3. Web — TM-001

Server-rendered, same style as stage 1: plain HTML forms, PRG
(POST → 303 back to the page), error banner re-renders the page with
values kept. All three pages sit behind `CookieAuthMiddleware`; a
browser without (or with a bad) cookie goes to `/login`.

### 3.1 Detail page — `GET /tasks/:id`

- **Route and entry:** `GET /tasks/:id`, linked from the task title on
  the list page. (Stage 1 list rows have no link; stage 2 makes the
  title a link to the detail page. That is the only list change.)
- **Layout, top to bottom:** title (heading), description paragraph,
  meta line (status capsule, assignee, created, updated), actions.
- **Fields shown:**
  - Title — as typed.
  - Description — as typed; when empty, "No description." in muted text,
    so the page never looks broken for an empty field.
  - Status — the display name (To Do, Doing, …), same capsule style as
    the list.
  - Assignee — the assignee's name ("Name (email)") resolved from
    `GET /users`; when nobody is assigned, "Unassigned". If the users
    load fails, the page still renders (a broken lookup must not take
    the page down, same rule as the list page's dropdown) and shows the
    assignee id's first 8 characters instead of a name.
  - Created / Updated — `YYYY-MM-DD HH:MM` each.
- **Actions:** "Edit" (link to `/tasks/:id/edit`), "Delete" (red button
  to the confirm page, §3.3), "← Back to tasks" (link to `/`, keeping
  the list filter and page the user came from where possible).
- **States:**
  - Not found (another owner's task, or a deleted one): the error page,
    404, "task not found".
  - Bad id (not a UUID): the error page, 400, "invalid task id".
  - Server error: the generic error page, 500.

### 3.2 Edit page — `GET /tasks/:id/edit` + `POST /tasks/:id/edit`

- **Form fields, in order, pre-filled with the current values:** Title
  (text, required), Description (textarea, optional), Status (select,
  the five statuses), Assignee (select: "Unassigned" first, then
  "Name (email)" from `GET /users`). Save button: "Save". Cancel link:
  back to the detail page, saving nothing.
- **Description is in the edit form although it is not in the create
  form.** The detail page displays the description and the API already
  accepts it, so an edit form without it would leave the field
  permanently empty and the detail's description line dead. Adding
  Description to the *create* form is a separate small follow-up, not
  TM-001. (This is a deliberate deviation from TM-001's "same fields as
  the create form" — recorded here so Sara and Neo can see it.)
- **Submit:** `POST /tasks/:id/edit` → on success, 303 to the detail
  page, showing the updated values. The web form sends all four fields
  every time, so the API's "nothing to update" case cannot happen from
  this form.
- **Assignee mapping:** the dropdown sends exactly one value, so the
  API's conflict rule (clear + set together) cannot happen either.
  "Unassigned" selected → `clear_assignee: true` (the assignee is
  removed). A user selected → `assignee_id` set to that user.
- **Validation errors:** the form re-renders with the entered values
  kept and the message on top — empty title ("title is required"),
  invalid status, unknown assignee ("assignee not found"). Same pattern
  as the stage-1 create form.
- **Edge:** if the current assignee is no longer in the users list
  (user deleted), keep them as the selected option (label = their id)
  so that saving without touching the dropdown does not silently
  unassign the task.
- **Not found / bad id:** same as the detail page (404 / 400 error
  pages). A task deleted while the edit form is open → the POST answers
  404 and the error page says "task not found".

### 3.3 Delete — `GET /tasks/:id/delete` (confirm) + `POST /tasks/:id/delete`

- **Confirm step:** deleting is a page, not a dialog — there is no
  JavaScript for a confirm box. `GET /tasks/:id/delete` shows: "Delete
  this task?" + the task title + "This cannot be undone." + two
  buttons, red "Delete" and "Cancel". Cancel goes back to the detail
  page; nothing is deleted.
- **Do it:** `POST /tasks/:id/delete` removes the task and 303-redirects
  to `/` (the list). There is no success message — arriving back on the
  list, with the task gone, is the confirmation (same as stage 1: a
  redirect, not a toast).
- **Second delete:** a task already deleted → the POST answers 404 and
  the error page says "task not found". Deleting from the confirm page
  of a task that no longer exists is the same 404.
- **Not found / bad id on the confirm page:** same error pages as the
  detail page.

### 3.4 Assignee selection (web)

- One dropdown, one pattern, in both forms: "Unassigned" first, then
  "Name (email)" per user, options from `GET /users` (the TM-003
  pattern from the create form, reused in the edit form).
- Empty users list → the dropdown shows "Unassigned" only; the task
  can still be created and edited unassigned.
- Users-load failure → the dropdown shows "Unassigned" only and the
  page still works (the list page already does this; the edit page
  must do the same).
- An assignee id that is not a user → 400, form re-rendered with
  values kept ("assignee not found").

## 4. iOS — TM-004

SwiftUI, same style as stage 1: `NavigationStack`, red error banners,
401 signs the user out, sheets for forms. Stage 2 adds the screens
stage 1 deliberately left out, mirroring web stage 2 (§3).

### 4.1 Detail view

- **Entry:** tapping a list row pushes the detail view. (Stage 1 rows
  are not tappable; making them `NavigationLink`s is the only list
  change in stage 2.)
- **Layout, top to bottom:** title, description, meta (status capsule,
  assignee, created, updated), actions. Same fields and same order as
  the web detail page (§3.1).
- **Fields shown:**
  - Title — as typed.
  - Description — as typed; when empty, "No description." in secondary
    text.
  - Status — the display name in the same capsule style as the list row.
  - Assignee — the assignee's name, resolved through `GET /users` (new
    client method, §4.4); when nobody is assigned, "Unassigned". While
    the users are loading, show "Loading…"; if the users load fails,
    fall back to the UUID prefix (the stage-1 list behaviour) rather
    than failing the whole screen.
  - Created / Updated — date style, same as the list's created date.
- **Actions:** "Edit" in the toolbar (opens the edit sheet, §4.2);
  "Delete" as a destructive button at the bottom of the screen (opens
  the confirm dialog, §4.3).
- **States:**
  - Loading: `ProgressView` while the task loads.
  - Not found (another owner's task, or a deleted one): a "Task not
    found." state with a Back button — the task is never shown, and its
    existence is never hinted at.
  - Network / server error: red banner with the server's message, same
    as the list; a retry happens on pull-to-refresh or on coming back
    to the screen.
  - 401: sign out (stage-1 pattern).

### 4.2 Edit view

- **Presentation:** a sheet, the same as the create form in stage 1.
  Title: "Edit task". Cancel in the toolbar dismisses without saving.
- **Form fields, in order, pre-filled with the current values:** Title
  (text field), Description (text editor, optional), Status (picker,
  the five display names), Assignee (picker: "Unassigned" first, then
  "Name (email)" from `GET /users`). Same fields and same order as the
  web edit form (§3.2) — including Description, for the same reason
  (the detail view shows it; the create form does not have it yet).
- **Assignee picker:** this is the picker TM-007 builds for the create
  form — one shared picker, used in both places. Until TM-007 lands,
  the edit sheet keeps the stage-1 "User UUID" text field only as a
  fallback; the picker is the specified behaviour. Picking "Unassigned"
  clears the assignee (`clear_assignee: true`); picking a user sets
  `assignee_id`.
- **Save:** the Save button is disabled until something changes — that
  is how the API's "nothing to update" 400 is avoided on iOS (the web
  form cannot do this without JavaScript, so it sends all fields; §5).
  On save, send only the fields that changed (`PATCH` partial), then
  dismiss the sheet and reload the detail view showing the updated
  values.
- **Validation errors:** the sheet stays open, the entered values stay,
  and the server's message shows in red — empty title, invalid status,
  unknown assignee. Same pattern as the create sheet.
- **Not found on save:** the task was deleted while editing → dismiss
  the sheet and show the detail view's "Task not found." state.

### 4.3 Delete

- **Confirm step:** native `confirmationDialog` — "Delete this task?"
  + the task title, with a destructive "Delete" button and "Cancel".
  (iOS has a native dialog; the web confirm page in §3.3 is the same
  step in server-rendered form.)
- **Do it:** `DELETE /tasks/:id` → 204 → pop back to the list and
  reload it. No success message — arriving back on the list, with the
  task gone, is the confirmation.
- **Second delete:** a task already deleted → 404 → treat it as already
  gone: pop back to the list and reload. No error is shown for a task
  that is already gone.
- **Delete failing for another reason** (network, 500): stay on the
  detail view and show the red banner; the task is still there.

### 4.4 API client additions (Dara's step 1)

The stage-1 client has login, `me`, list, and create. Stage 2 adds,
each with tests following the stage-1 patterns (`httpBodyStream`
helper for `URLProtocol` tests):

- `getTask(token:id:)` — `GET /tasks/:id` → 200 `TaskItem`; 404 →
  notFound; 401 → unauthorized.
- `updateTask(token:id:fields:)` — `PATCH /tasks/:id`, partial fields
  + `clear_assignee` → 200 `TaskItem`; 400 on an empty body or on
  `clear_assignee` together with `assignee_id`; 404 → notFound.
- `deleteTask(token:id:)` — `DELETE /tasks/:id` → 204, no body;
  404 → notFound.
- `listUsers(token:)` — `GET /users` → 200 `[User]`; feeds the
  assignee picker (§4.2) and the name lookup on the detail view (§4.1).
  This is the same call TM-007 needs for the create-form picker, so it
  is built once and shared.

## 5. Web ↔ iOS consistency

| | Web (TM-001) | iOS (TM-004) |
| --- | --- | --- |
| Detail entry | Title link on the list | Tap the list row |
| Detail fields | Title, Description, Status, Assignee, Created, Updated | Same, same order |
| Assignee shown as | "Name (email)" / "Unassigned" | Same |
| Edit presentation | Own page (`/tasks/:id/edit`) | Sheet, same as create |
| Edit fields | Title, Description, Status, Assignee | Same, same order |
| Save sends | All fields (full form) | Only changed fields |
| Save with no change | Not possible (all fields sent) | Save disabled |
| Clear assignee | "Unassigned" in the dropdown | "Unassigned" in the picker |
| Delete confirm | Confirm page (§3.3) | Native dialog (§4.3) |
| After delete | 303 to `/` | Pop to list + reload |
| Not found | Error page, 404 | "Task not found." state |
| 401 | Redirect to `/login` | Sign out |
| Validation error | Re-render, values kept | Sheet stays, values kept |

Two deliberate differences, and only these two: the web form sends all
fields because plain HTML cannot track "what changed" without
JavaScript, while iOS disables Save until something changes; and the
delete confirm is a page on web and a native dialog on iOS, because
that is what each platform has. Everything the user sees — fields,
labels, order, messages — is the same.

## 6. Gaps and out of scope

- **Description is missing from the create forms** (web list page and
  iOS create sheet). Both still send `description: ""`. The edit form
  in this spec adds it (§3.2, §4.2); adding it to create is a separate
  small follow-up, not TM-001 or TM-004.
- **iOS list rows still show the assignee as a UUID prefix**
  ("Assignee: a1b2c3d4"). The detail view in this spec already shows
  the name; fixing the list row is TM-010.
- **CSRF token on web forms.** The login cookie is `SameSite=Lax`
  today, which is the current defence. If the token work (TM-011)
  lands first, the stage-2 forms carry the token and a missing token
  answers 403 (TM-001's criterion) — the forms in this spec must not
  break that; they just do not add it themselves.
- **No success message on either platform.** After a save or a delete
  the user lands back where the result is visible (detail page, list).
  Same as stage 1 — a redirect / dismiss is the confirmation.
- **Out of scope for stage 2:** sign-up screen (TM-009), JWT
  hardening (TM-008), comments and history (TM-012).

---

*Basis: backend API and web stage 1 on master, iOS stage 1 on master
(`c5ddc59`), TM-001 / TM-004 / TM-006 task files. Written for Kian
(TM-001) and Dara (TM-004) to build from; Sara reviews, Neo merges.*
