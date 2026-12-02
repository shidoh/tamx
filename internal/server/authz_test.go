package server

import (
	"testing"

	"github.com/shidoh/tamx/internal/store"
)

func TestRights(t *testing.T) {
	sam := store.User{Name: "sam", Admin: true}
	jack := store.User{Name: "jack"}
	pete := store.User{Name: "pete"}
	alex := store.User{Name: "alex"}
	dev := store.Group{Name: "dev", Managers: []string{"jack"}, Members: []string{"jack", "pete"}}
	ops := store.Group{Name: "ops", Managers: []string{"sam"}}
	groups := []store.Group{dev, ops}

	tests := []struct {
		name       string
		user       store.User
		manage     bool // canManageMembers(user, dev)
		managed    []string
		hasAdminRl bool
	}{
		{"admin", sam, true, []string{"dev", "ops"}, true},
		{"manager of the group", jack, true, []string{"dev"}, true},
		{"member who is not a manager", pete, false, nil, false},
		{"plain user", alex, false, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := canManageMembers(tc.user, dev); got != tc.manage {
				t.Errorf("canManageMembers = %v, want %v", got, tc.manage)
			}
			var names []string
			for _, g := range managedGroups(tc.user, groups) {
				names = append(names, g.Name)
			}
			if len(names) != len(tc.managed) {
				t.Fatalf("managedGroups = %v, want %v", names, tc.managed)
			}
			for i := range names {
				if names[i] != tc.managed[i] {
					t.Fatalf("managedGroups = %v, want %v", names, tc.managed)
				}
			}
			if got := hasAdminRole(tc.user, groups); got != tc.hasAdminRl {
				t.Errorf("hasAdminRole = %v, want %v", got, tc.hasAdminRl)
			}
		})
	}
	if !isAdmin(sam) || isAdmin(jack) {
		t.Error("isAdmin must follow the Admin flag only")
	}
	if canManageMembers(jack, ops) {
		t.Error("a manager of dev must not manage ops")
	}
}
