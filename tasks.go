package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	inertia "github.com/romsar/gonertia"
)

type taskInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
	Priority    string `json:"priority"`
	DueDate     string `json:"dueDate"`
	AssigneeID  *int64 `json:"assigneeId"`
}

func validStatus(status string) bool {
	return status == "todo" || status == "doing" || status == "done"
}

// clean trims the input and returns any validation problems.
func (in *taskInput) clean() map[string]string {
	in.Title = strings.TrimSpace(in.Title)
	in.Description = strings.TrimSpace(in.Description)
	problems := map[string]string{}
	if in.Title == "" {
		problems["title"] = "A title is required."
	} else if utf8.RuneCountInString(in.Title) > 200 {
		problems["title"] = "Use at most 200 characters."
	}
	if utf8.RuneCountInString(in.Description) > 5000 {
		problems["description"] = "Use at most 5,000 characters."
	}
	if !validStatus(in.Status) {
		problems["status"] = "Choose a valid status."
	}
	if in.Priority != "low" && in.Priority != "medium" && in.Priority != "high" {
		problems["priority"] = "Choose a valid priority."
	}
	if in.DueDate != "" {
		if _, err := time.Parse(time.DateOnly, in.DueDate); err != nil {
			problems["dueDate"] = "Enter a valid date."
		}
	}
	return problems
}

func (a *app) listTasks(c *gin.Context) {
	w, ctx := currentWorkspace(c), c.Request.Context()
	tasks, err := a.store.tasks(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	members, err := a.store.members(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.render(c, "Tasks/Index", inertia.Props{"tasks": tasks, "members": members, "limits": limitsByPlan[w.Plan]})
}

func (a *app) createTask(c *gin.Context) {
	w := currentWorkspace(c)
	board := workspacePath(w.ID, "tasks")
	var in taskInput
	if !bind(c, &in) {
		return
	}
	if problems := in.clean(); len(problems) > 0 {
		a.redirect(c, board, flash{Errors: problems})
		return
	}
	err := a.store.createTask(c.Request.Context(), w.ID, currentUser(c).ID, in)
	switch {
	case errors.Is(err, errTaskLimit):
		a.redirect(c, board, flash{Errors: map[string]string{"title": fmt.Sprintf(
			"This workspace has reached its %d-task limit. Delete tasks or upgrade to Pro.", limitsByPlan[w.Plan].Tasks)}})
	case errors.Is(err, errBadAssignee):
		a.redirect(c, board, flash{Errors: map[string]string{"assigneeId": "Choose a member of this workspace."}})
	case err != nil:
		a.fail(c, err)
	default:
		a.redirect(c, board, flash{Message: "Task added."})
	}
}

func (a *app) editTask(c *gin.Context) {
	w, ctx := currentWorkspace(c), c.Request.Context()
	t, err := a.store.task(ctx, w.ID, paramID(c))
	if err != nil {
		a.fail(c, err)
		return
	}
	members, err := a.store.members(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	a.render(c, "Tasks/Edit", inertia.Props{"task": t, "members": members})
}

func (a *app) updateTask(c *gin.Context) {
	w, id := currentWorkspace(c), paramID(c)
	var in taskInput
	if !bind(c, &in) {
		return
	}
	edit := workspacePath(w.ID, fmt.Sprintf("tasks/%d/edit", id))
	if problems := in.clean(); len(problems) > 0 {
		a.redirect(c, edit, flash{Errors: problems})
		return
	}
	err := a.store.updateTask(c.Request.Context(), w.ID, id, in)
	if errors.Is(err, errBadAssignee) {
		a.redirect(c, edit, flash{Errors: map[string]string{"assigneeId": "Choose a member of this workspace."}})
		return
	}
	a.done(c, err, workspacePath(w.ID, "tasks"), "Task saved.")
}

func (a *app) moveTask(c *gin.Context) {
	w := currentWorkspace(c)
	var in struct {
		Status string `json:"status"`
	}
	if !bind(c, &in) {
		return
	}
	board := workspacePath(w.ID, "tasks")
	if !validStatus(in.Status) {
		a.redirect(c, board, flash{Error: "Choose a valid status."})
		return
	}
	a.done(c, a.store.setTaskStatus(c.Request.Context(), w.ID, paramID(c), in.Status), board, "")
}

func (a *app) deleteTask(c *gin.Context) {
	w := currentWorkspace(c)
	a.done(c, a.store.deleteTask(c.Request.Context(), w.ID, paramID(c)), workspacePath(w.ID, "tasks"), "Task deleted.")
}

// done finishes a write: an error page on failure, otherwise a redirect.
func (a *app) done(c *gin.Context, err error, path, message string) {
	if err != nil {
		a.fail(c, err)
		return
	}
	a.redirect(c, path, flash{Message: message})
}
