package rules

import (
	"testing"

	"github.com/shidoh/tamx/internal/model"
	"github.com/stretchr/testify/require"
)

func TestRoute(t *testing.T) {
	rs := []model.Rule{
		{ID: 1, Position: 1, Cond: model.Condition{From: "releases", Kind: model.KindInfo}, Act: model.Action{Folder: "релизы", MarkRead: true}},
		{ID: 2, Position: 2, Cond: model.Condition{From: "jack", SubjectContains: "billing"}, Act: model.Action{Folder: "corp/billing"}},
	}
	inbox := model.Action{Folder: model.FolderInbox}
	tests := []struct {
		name   string
		msg    model.Message
		groups []string
		want   model.Action
	}{
		{"info from group member", model.Message{From: "alex", Kind: model.KindInfo, Subject: "v1"}, []string{"releases"}, rs[0].Act},
		{"request from jack with billing", model.Message{From: "jack", Kind: model.KindRequest, Subject: "Миграция BILLING"}, nil, rs[1].Act},
		{"jack without billing", model.Message{From: "jack", Kind: model.KindRequest, Subject: "hello"}, nil, inbox},
		{"both match, first wins", model.Message{From: "jack", Kind: model.KindInfo, Subject: "billing release"}, []string{"releases"}, rs[0].Act},
		{"wrong kind", model.Message{From: "alex", Kind: model.KindRequest}, []string{"releases"}, inbox},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, Route(rs, tc.msg, "me", tc.groups))
		})
	}
}

func TestRouteOrdersByPosition(t *testing.T) {
	rs := []model.Rule{
		{Position: 2, Cond: model.Condition{From: "a"}, Act: model.Action{Folder: "second"}},
		{Position: 1, Cond: model.Condition{From: "a"}, Act: model.Action{Folder: "first"}},
	}
	require.Equal(t, "first", Route(rs, model.Message{From: "a"}, "me", nil).Folder)
}

func TestRouteToCondition(t *testing.T) {
	personal := []model.Rule{{Position: 1, Cond: model.Condition{To: "me"}, Act: model.Action{Folder: "Личное"}}}
	require.Equal(t, "Личное", Route(personal, model.Message{To: []string{"bob"}}, "bob", nil).Folder)
	require.Equal(t, model.FolderInbox, Route(personal, model.Message{To: []string{"team"}}, "bob", nil).Folder)

	group := []model.Rule{{Position: 1, Cond: model.Condition{To: "team"}, Act: model.Action{Folder: "Команда"}}}
	require.Equal(t, "Команда", Route(group, model.Message{To: []string{"team"}}, "bob", nil).Folder)
	require.Equal(t, model.FolderInbox, Route(group, model.Message{To: []string{"bob"}}, "bob", nil).Folder)
}

func TestRouteThreadAndSubjectCase(t *testing.T) {
	rs := []model.Rule{{Position: 1, Cond: model.Condition{ThreadID: 7, SubjectContains: "BILLING"}, Act: model.Action{Folder: "t"}}}
	require.Equal(t, "t", Route(rs, model.Message{ThreadID: 7, Subject: "billing"}, "me", nil).Folder)
	require.Equal(t, model.FolderInbox, Route(rs, model.Message{ThreadID: 8, Subject: "billing"}, "me", nil).Folder)
}

func TestRouteToMeMatchesEndpoints(t *testing.T) {
	personal := []model.Rule{{Position: 1, Cond: model.Condition{To: "me"}, Act: model.Action{Folder: "Личное"}}}
	require.Equal(t, "Личное", Route(personal, model.Message{To: []string{"bob+hermes.home"}}, "bob", nil).Folder)
	require.Equal(t, model.FolderInbox, Route(personal, model.Message{To: []string{"bobby+cli.pc"}}, "bob", nil).Folder)
}

func TestRouteFromMatchesPersonAtAnyEndpoint(t *testing.T) {
	rs := []model.Rule{{Position: 1, Cond: model.Condition{From: "sam"}, Act: model.Action{Folder: "R"}}}
	require.Equal(t, "R", Route(rs, model.Message{From: "sam+cli.laptop"}, "me", nil).Folder)
	require.Equal(t, "R", Route(rs, model.Message{From: "sam"}, "me", nil).Folder)
	require.Equal(t, model.FolderInbox, Route(rs, model.Message{From: "sam2+cli.laptop"}, "me", nil).Folder)
}
