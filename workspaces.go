package main

import (
	"errors"
	"strings"

	"github.com/gin-gonic/gin"
	inertia "github.com/romsar/gonertia"
)

func (a *app) home(c *gin.Context) {
	u := currentUser(c)
	if u == nil {
		a.render(c, "Landing", inertia.Props{"freeLimits": limitsByPlan[planFree]})
		return
	}
	list, err := a.store.workspacesFor(c.Request.Context(), u.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	if len(list) == 0 {
		a.redirect(c, "/workspaces/new", flash{})
		return
	}
	a.redirect(c, workspacePath(list[0].ID, "tasks"), flash{})
}

type nameInput struct {
	Name string `json:"name"`
}

func (a *app) showNewWorkspace(c *gin.Context) { a.render(c, "Workspaces/New", nil) }

func (a *app) createWorkspace(c *gin.Context) {
	var in nameInput
	if !bind(c, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if message := nameError(name); message != "" {
		a.redirect(c, "/workspaces/new", flash{Errors: map[string]string{"name": message}})
		return
	}
	id, err := a.store.createWorkspace(c.Request.Context(), currentUser(c).ID, name)
	a.done(c, err, workspacePath(id, "tasks"), "Workspace created.")
}

func (a *app) showSettings(c *gin.Context) { a.render(c, "Workspaces/Settings", nil) }

func (a *app) updateSettings(c *gin.Context) {
	w := currentWorkspace(c)
	var in nameInput
	if !bind(c, &in) {
		return
	}
	path, name := workspacePath(w.ID, "settings"), strings.TrimSpace(in.Name)
	if message := nameError(name); message != "" {
		a.redirect(c, path, flash{Errors: map[string]string{"name": message}})
		return
	}
	a.done(c, a.store.renameWorkspace(c.Request.Context(), w.ID, name), path, "Workspace renamed.")
}

func (a *app) listMembers(c *gin.Context) {
	w, ctx := currentWorkspace(c), c.Request.Context()
	members, err := a.store.members(ctx, w.ID)
	if err != nil {
		a.fail(c, err)
		return
	}
	pending := []invitation{}
	if w.canManage() {
		if pending, err = a.store.invitations(ctx, w.ID); err != nil {
			a.fail(c, err)
			return
		}
	}
	a.render(c, "Workspaces/Members", inertia.Props{
		"members": members, "invitations": pending, "limits": limitsByPlan[w.Plan],
	})
}

func (a *app) changeRole(c *gin.Context) {
	w := currentWorkspace(c)
	var in struct {
		Role string `json:"role"`
	}
	if !bind(c, &in) {
		return
	}
	path := workspacePath(w.ID, "members")
	if in.Role != roleAdmin && in.Role != roleMember {
		a.redirect(c, path, flash{Error: "Choose a valid role."})
		return
	}
	a.done(c, a.store.setRole(c.Request.Context(), w.ID, paramID(c), in.Role), path, "Role updated.")
}

// removeMember lets owners remove anyone but themselves, admins remove plain
// members, and everyone except the owner leave.
func (a *app) removeMember(c *gin.Context) {
	w, id := currentWorkspace(c), paramID(c)
	path, message, onlyRole := workspacePath(w.ID, "members"), "Member removed.", ""
	if id == currentUser(c).ID {
		path, message = "/", "" // "/" redirects again, so a flash is not needed
	} else if !w.canManage() {
		a.redirect(c, path, flash{Error: "Only admins can remove members."})
		return
	} else if w.Role == roleAdmin {
		onlyRole = roleMember
	}
	err := a.store.removeMember(c.Request.Context(), w.ID, id, onlyRole)
	if errors.Is(err, errNotFound) {
		a.redirect(c, workspacePath(w.ID, "members"), flash{Error: "That person cannot be removed."})
		return
	}
	a.done(c, err, path, message)
}

func (a *app) inviteMember(c *gin.Context) {
	w := currentWorkspace(c)
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if !bind(c, &in) {
		return
	}
	email, path := normalizeEmail(in.Email), workspacePath(w.ID, "members")
	reject := func(field, message string) {
		a.redirect(c, path, flash{Errors: map[string]string{field: message}})
	}
	if !validEmail(email) {
		reject("email", "Enter a valid email address.")
		return
	}
	if in.Role != roleMember && !(in.Role == roleAdmin && w.Role == roleOwner) {
		reject("role", "You cannot invite someone with that role.")
		return
	}
	token := newToken()
	err := a.store.invite(c.Request.Context(), w.ID, email, in.Role, hashToken(token))
	switch {
	case errors.Is(err, errAlreadyMember):
		reject("email", "That person is already a member.")
	case errors.Is(err, errMemberLimit):
		reject("email", "This workspace has no free seats. Upgrade to Pro to invite more people.")
	case err != nil:
		a.fail(c, err)
	default:
		a.redirect(c, path, flash{
			Message: "Invitation created. Send this link to " + email + ". It is shown only once.",
			Link:    a.cfg.appURL + "/invite/" + token,
		})
	}
}

func (a *app) revokeInvitation(c *gin.Context) {
	w := currentWorkspace(c)
	a.done(c, a.store.revokeInvitation(c.Request.Context(), w.ID, paramID(c)), workspacePath(w.ID, "members"), "Invitation revoked.")
}

func (a *app) showInvitation(c *gin.Context) {
	token := c.Param("token")
	inv, err := a.store.invitationByToken(c.Request.Context(), hashToken(token))
	if errors.Is(err, errNotFound) {
		a.render(c, "Invitation", inertia.Props{"invite": nil})
		return
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	a.render(c, "Invitation", inertia.Props{
		"invite": gin.H{"token": token, "email": inv.Email, "workspace": inv.workspaceName},
	})
}

func (a *app) acceptInvitation(c *gin.Context) {
	ctx, token, u := c.Request.Context(), c.Param("token"), currentUser(c)
	path := "/invite/" + token
	inv, err := a.store.invitationByToken(ctx, hashToken(token))
	if errors.Is(err, errNotFound) {
		a.redirect(c, path, flash{})
		return
	}
	if err != nil {
		a.fail(c, err)
		return
	}
	if inv.Email != u.Email {
		a.redirect(c, path, flash{Error: "This invitation is for " + inv.Email + "."})
		return
	}
	err = a.store.acceptInvitation(ctx, inv, u.ID)
	if errors.Is(err, errMemberLimit) {
		a.redirect(c, path, flash{Error: "This workspace is full. Ask its owner to upgrade."})
		return
	}
	a.done(c, err, workspacePath(inv.workspaceID, "tasks"), "Welcome to "+inv.workspaceName+".")
}
