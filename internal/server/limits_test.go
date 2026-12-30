package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/api"
	"github.com/shidoh/tamx/internal/model"
)

const (
	ruleLimitText      = "at most 100 rules per user; remove one before adding another"
	subjectLimitText   = "bad_rule: subject_contains must be at most 300 characters"
	recipientLimitText = "to must have at most 100 different addresses, got 101"
)

// insertRule writes a rule past AddRule, as one stored before the limits existed.
func (e *env) insertRule(t *testing.T, user string, c model.Condition, folder string) {
	t.Helper()
	conn, err := sql.Open("sqlite", "file:"+filepath.Join(e.dir, "tamx.db")+"?_pragma=busy_timeout(5000)")
	require.NoError(t, err)
	defer func() { require.NoError(t, conn.Close()) }()
	cond, err := json.Marshal(c)
	require.NoError(t, err)
	act, err := json.Marshal(model.Action{Folder: folder})
	require.NoError(t, err)
	uid := e.userID(t, user)
	_, err = conn.Exec(`INSERT INTO rules(user_id, position, cond_json, action_json)
		VALUES(?, (SELECT COALESCE(MAX(position),0)+1 FROM rules WHERE user_id=?), ?, ?)`, uid, uid, string(cond), string(act))
	require.NoError(t, err)
}

// addUsers creates n users and returns their names.
func (e *env) addUsers(t *testing.T, n int) []string {
	t.Helper()
	names := make([]string, n)
	for i := range names {
		names[i] = "u" + itoa(int64(i))
		_, err := e.db.CreateUser(context.Background(), 0, names[i], false)
		require.NoError(t, err)
	}
	return names
}

func (e *env) addRule(t *testing.T, user string, r api.Rule) *http.Response {
	t.Helper()
	return e.postJSON(t, user, "/api/v1/rules", r)
}

func (e *env) listRules(t *testing.T, user string) []api.Rule {
	t.Helper()
	return decode[api.RuleList](t, e.do(t, user, http.MethodGet, "/api/v1/rules", nil)).Rules
}

func TestRuleCountLimit(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 100; i++ {
		require.Equal(t, http.StatusOK, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}).StatusCode, "rule %d", i+1)
	}
	d := requireError(t, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}), http.StatusConflict, "conflict")
	require.Equal(t, ruleLimitText, d.Message)
	require.Len(t, e.listRules(t, "jack"), 100)
	require.Equal(t, http.StatusOK, e.addRule(t, "pete", api.Rule{From: "me", Folder: "f"}).StatusCode, "the cap is per user")
}

func TestRuleCountLimitHoldsForParallelAdds(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < 95; i++ {
		require.Equal(t, http.StatusOK, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}).StatusCode)
	}
	statuses := make([]int, 20)
	var wg sync.WaitGroup
	for i := range statuses {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req, err := http.NewRequest(http.MethodPost, e.srv.URL+"/api/v1/rules", strings.NewReader(`{"from":"me","folder":"f"}`))
			if err != nil {
				return
			}
			req.Header.Set("Authorization", "Bearer "+e.tokens["jack"])
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			statuses[i] = resp.StatusCode
			_ = resp.Body.Close()
		}()
	}
	wg.Wait()
	counts := map[int]int{}
	for _, s := range statuses {
		counts[s]++
	}
	require.Equal(t, map[int]int{http.StatusOK: 5, http.StatusConflict: 15}, counts)
	require.Len(t, e.listRules(t, "jack"), 100)
}

func TestRulesAboveTheCapKeepWorkingAndAreRemovable(t *testing.T) {
	e := newEnv(t)
	// Rules stored before the limits existed: written straight to the database.
	for i := 0; i < 101; i++ {
		e.insertRule(t, "jack", model.Condition{From: "pete"}, "other")
	}
	long := strings.Repeat("я", 301)
	e.insertRule(t, "jack", model.Condition{SubjectContains: long}, "long")

	rules := e.listRules(t, "jack")
	require.Len(t, rules, 102)
	require.Equal(t, http.StatusOK, e.postJSON(t, "me", "/api/v1/messages",
		api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	require.Equal(t, http.StatusOK, e.postJSON(t, "pete", "/api/v1/messages",
		api.SendRequest{To: []string{"jack"}, Subject: "s", Body: "b", Kind: "info"}).StatusCode)
	require.Len(t, decode[api.MessageList](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages?folder=other", nil)).Messages, 1)

	requireError(t, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}), http.StatusConflict, "conflict")
	remove := func(id int64) {
		t.Helper()
		require.Equal(t, http.StatusNoContent, e.do(t, "jack", http.MethodDelete, "/api/v1/rules/"+itoa(id), nil).StatusCode)
	}
	remove(rules[0].ID)
	remove(rules[1].ID)
	requireError(t, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}), http.StatusConflict, "conflict")
	remove(rules[2].ID)
	require.Equal(t, http.StatusOK, e.addRule(t, "jack", api.Rule{From: "me", Folder: "f"}).StatusCode)
}

func TestSubjectContainsLimitCountsRunes(t *testing.T) {
	e := newEnv(t)
	at := strings.Repeat("я", 300) // 600 bytes
	require.Equal(t, http.StatusOK, e.addRule(t, "jack", api.Rule{SubjectContains: at, Folder: "f"}).StatusCode)

	d := requireError(t, e.addRule(t, "jack", api.Rule{SubjectContains: at + "я", Folder: "f"}),
		http.StatusBadRequest, "bad_request")
	require.Equal(t, subjectLimitText, d.Message)
	require.Len(t, e.listRules(t, "jack"), 1)
}

func TestRecipientLimit(t *testing.T) {
	e := newEnv(t)
	names := e.addUsers(t, 101)
	send := func(to []string) *http.Response {
		return e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{To: to, Subject: "s", Body: "b", Kind: "info"})
	}

	d := requireError(t, send(names), http.StatusBadRequest, "bad_request")
	require.Equal(t, recipientLimitText, d.Message)

	// 100 different addresses, repeated: duplicates do not count.
	at := append(append([]string{}, names[:100]...), names[:100]...)
	resp := send(at)
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, names[:100], decode[api.MessageRef](t, resp).To)
}

func TestRecipientDuplicatesRemovedInOrder(t *testing.T) {
	e := newEnv(t)
	// register pete's endpoint
	require.Equal(t, http.StatusOK, e.do(t, "pete", http.MethodGet, "/api/v1/messages", nil, api.EndpointHeader, "claude.mac").StatusCode)

	resp := e.postJSON(t, "me", "/api/v1/messages", api.SendRequest{
		To:      []string{"pete+claude.mac", "jack", "pete", "jack@acme", "pete+claude.mac", "jack", "pete"},
		Subject: "s", Body: "b", Kind: "info",
	})
	require.Equal(t, http.StatusOK, resp.StatusCode)
	sent := decode[api.MessageRef](t, resp)
	require.Equal(t, []string{"pete+claude.mac", "jack", "pete"}, sent.To)
	got := decode[api.Message](t, e.do(t, "jack", http.MethodGet, "/api/v1/messages/"+itoa(sent.ID), nil))
	require.Equal(t, []string{"pete+claude.mac", "jack", "pete"}, got.To)
}
