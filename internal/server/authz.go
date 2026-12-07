package server

import (
	"slices"

	"github.com/shidoh/tamx/internal/store"
)

// isAdmin says whether u is an administrator.
func isAdmin(u store.User) bool { return u.Admin }

// isManager says whether u manages g.
func isManager(u store.User, g store.Group) bool { return slices.Contains(g.Managers, u.Name) }

// canManageMembers says whether u may add or remove members of g: an administrator or a manager of g.
func canManageMembers(u store.User, g store.Group) bool { return isAdmin(u) || isManager(u, g) }

// managedGroups returns the groups u may manage: all of them for an administrator, else those u manages.
func managedGroups(u store.User, gs []store.Group) []store.Group {
	var out []store.Group
	for _, g := range gs {
		if canManageMembers(u, g) {
			out = append(out, g)
		}
	}
	return out
}

// hasAdminRole says whether u is an administrator or manages at least one group.
func hasAdminRole(u store.User, gs []store.Group) bool {
	return isAdmin(u) || len(managedGroups(u, gs)) > 0
}

// visibleMembers is the member list of g as u may see it: all of it, unless the list is hidden
// and u is neither a member, a manager of g nor an administrator; then it is empty and hidden
// is how many members there are.
func visibleMembers(u store.User, g store.Group) (members []string, hidden int) {
	if !g.MembersHidden || isAdmin(u) || isManager(u, g) || slices.Contains(g.Members, u.Name) {
		return g.Members, 0
	}
	return []string{}, len(g.Members)
}
