package cli_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/shidoh/tamx/internal/client"
)

func TestAdminUserTokenRevokesOldToken(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	old := e.tokens["ivan"]
	out, err := run(t, meCfg, "admin", "user", "token", "ivan")
	require.NoError(t, err)
	fresh := strings.TrimSpace(out)

	_, err = client.New(e.url, old, nil).Me(context.Background())
	var apiErr *client.APIError
	require.True(t, errors.As(err, &apiErr), "%v", err)
	require.Equal(t, http.StatusUnauthorized, apiErr.Status)
	me, err := client.New(e.url, fresh, nil).Me(context.Background())
	require.NoError(t, err)
	require.Equal(t, "ivan", me.Name)
}

func TestAdminAuditRejectsNonPositiveLimit(t *testing.T) {
	e := newEnv(t)
	meCfg, _ := e.login(t, "me")
	for _, l := range []string{"-5", "0"} {
		_, err := run(t, meCfg, "admin", "audit", "--limit", l)
		require.ErrorContains(t, err, "limit must be positive", l)
	}
	_, err := run(t, meCfg, "admin", "audit")
	require.NoError(t, err)
}
