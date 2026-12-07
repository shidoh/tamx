package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/shidoh/tamx/internal/api"
)

// AdminCreateUser creates a user and returns its token.
func (c *Client) AdminCreateUser(ctx context.Context, name string, admin bool) (string, error) {
	var tr api.TokenResponse
	err := c.do(ctx, http.MethodPost, "/admin/users", api.CreateUserRequest{Name: name, Admin: admin}, &tr)
	return tr.Token, err
}

// AdminRotateToken issues a new token for a user.
func (c *Client) AdminRotateToken(ctx context.Context, name string) (string, error) {
	var tr api.TokenResponse
	err := c.do(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(name)+"/token", nil, &tr)
	return tr.Token, err
}

// AdminCreateGroup creates a group.
func (c *Client) AdminCreateGroup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodPost, "/admin/groups", api.CreateGroupRequest{Name: name}, nil)
}

// AdminAddMember adds a user to a group.
func (c *Client) AdminAddMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, memberPath(group, user), nil, nil)
}

// AdminRemoveMember removes a user from a group.
func (c *Client) AdminRemoveMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, memberPath(group, user), nil, nil)
}

func memberPath(group, user string) string {
	return "/admin/groups/" + url.PathEscape(group) + "/members/" + url.PathEscape(user)
}

// AdminUsers lists every user with rights, state and endpoints.
func (c *Client) AdminUsers(ctx context.Context) ([]api.UserInfo, error) {
	return get[[]api.UserInfo](ctx, c, "/admin/users")
}

// AdminUserAction applies one of disable, enable, admin, unadmin to a user.
func (c *Client) AdminUserAction(ctx context.Context, name, action string) error {
	return c.do(ctx, http.MethodPost, "/admin/users/"+url.PathEscape(name)+"/"+url.PathEscape(action), nil, nil)
}

// AdminDeleteUser deletes a user for good; the letters they sent stay.
func (c *Client) AdminDeleteUser(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/admin/users/"+url.PathEscape(name), nil, nil)
}

// AdminDeleteGroup deletes a group with its memberships.
func (c *Client) AdminDeleteGroup(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, groupPath(name), nil, nil)
}

// AdminSetGroupPost sets who may write to a group: anyone, members or announce (managers only).
func (c *Client) AdminSetGroupPost(ctx context.Context, name, mode string) error {
	return c.do(ctx, http.MethodPost, groupPath(name)+"/post", api.GroupPostRequest{Mode: mode}, nil)
}

// AdminSetGroupMembersHidden hides a group's member list from people outside it, or shows it again.
func (c *Client) AdminSetGroupMembersHidden(ctx context.Context, name string, hidden bool) error {
	return c.do(ctx, http.MethodPost, groupPath(name)+"/members-hidden", api.GroupMembersHiddenRequest{Hidden: hidden}, nil)
}

// AdminSetGroupOpen opens or closes a group for self-service joining.
func (c *Client) AdminSetGroupOpen(ctx context.Context, name string, open bool) error {
	return c.do(ctx, http.MethodPost, groupPath(name)+"/open", api.GroupOpenRequest{Open: open}, nil)
}

// AdminAddManager makes a user a manager of a group.
func (c *Client) AdminAddManager(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, groupPath(group)+"/managers/"+url.PathEscape(user), nil, nil)
}

// AdminRemoveManager takes the manager role of a group from a user.
func (c *Client) AdminRemoveManager(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, groupPath(group)+"/managers/"+url.PathEscape(user), nil, nil)
}

// AdminAudit returns up to limit newest audit entries; 0 means the server default.
func (c *Client) AdminAudit(ctx context.Context, limit int) ([]api.AuditEntry, error) {
	path := "/admin/audit"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	return get[[]api.AuditEntry](ctx, c, path)
}

func groupPath(name string) string { return "/admin/groups/" + url.PathEscape(name) }

// Groups lists all groups and whether the caller is a member.
func (c *Client) Groups(ctx context.Context) ([]api.Group, error) {
	return get[[]api.Group](ctx, c, "/groups")
}

// JoinGroup adds the caller to an open group.
func (c *Client) JoinGroup(ctx context.Context, group string) error {
	return c.do(ctx, http.MethodPost, "/groups/"+url.PathEscape(group)+"/join", nil, nil)
}

// LeaveGroup removes the caller from a group.
func (c *Client) LeaveGroup(ctx context.Context, group string) error {
	return c.do(ctx, http.MethodPost, "/groups/"+url.PathEscape(group)+"/leave", nil, nil)
}

// GroupAddMember adds a user to a group the caller manages.
func (c *Client) GroupAddMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodPost, managedMemberPath(group, user), nil, nil)
}

// GroupRemoveMember removes a user from a group the caller manages.
func (c *Client) GroupRemoveMember(ctx context.Context, group, user string) error {
	return c.do(ctx, http.MethodDelete, managedMemberPath(group, user), nil, nil)
}

func managedMemberPath(group, user string) string {
	return "/groups/" + url.PathEscape(group) + "/members/" + url.PathEscape(user)
}

// AdminRemoveEndpoint forgets an endpoint of a user, freeing a place under the endpoint cap.
func (c *Client) AdminRemoveEndpoint(ctx context.Context, name, endpoint string) error {
	return c.do(ctx, http.MethodDelete, "/admin/users/"+url.PathEscape(name)+"/endpoints/"+url.PathEscape(endpoint), nil, nil)
}
