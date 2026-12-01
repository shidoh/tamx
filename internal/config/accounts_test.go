package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// one is a config with a single account named "default".
func one(url, token string) Client {
	return Client{Accounts: []Account{{Name: "default", ServerURL: url, Token: token}}}
}

func writeRaw(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestLoadLegacySingleAccount(t *testing.T) {
	path := writeRaw(t, "server_url = \"https://old\"\ntoken = \"tok\"\ninbox_dir = \"/in\"\nmachine = \"laptop\"\n")

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := []Account{{Name: "default", ServerURL: "https://old", Token: "tok"}}
	if !reflect.DeepEqual(got.Accounts, want) || got.DefaultAccount != "default" || got.InboxDir != "/in" {
		t.Fatalf("legacy config: got %+v", got)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "accounts") {
		t.Fatalf("Load must not rewrite the file:\n%s", raw)
	}
}

func TestAccountsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	want := Client{
		Machine: "laptop", InboxDir: "/in", AllowedDirs: []string{"/a"}, DefaultAccount: "work",
		Accounts: []Account{
			{Name: "home", ServerURL: "https://home", Token: "t1", Team: "fam"},
			{Name: "work", ServerURL: "https://work", Token: "t2", Team: "corp"},
		},
	}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), "[[accounts]]") {
		t.Fatalf("accounts not written as [[accounts]]:\n%s", raw)
	}
}

func TestLoadDefaultAccountIsFirstWhenUnset(t *testing.T) {
	path := writeRaw(t, "machine = \"m\"\n[[accounts]]\nname = \"b\"\nserver_url = \"u\"\ntoken = \"t\"\n[[accounts]]\nname = \"a\"\nserver_url = \"u2\"\ntoken = \"t2\"\n")
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.DefaultAccount != "b" {
		t.Fatalf("DefaultAccount: got %q, want b", got.DefaultAccount)
	}
}

func TestLoadRejectsBadConfigs(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"unknown key":      {"machine = \"m\"\nserver_ulr = \"x\"\n", "unknown key server_ulr"},
		"unknown acc key":  {"[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\nteam_name = \"x\"\n", "unknown key accounts.team_name"},
		"bad name":         {"[[accounts]]\nname = \"Bad Name\"\nserver_url = \"u\"\ntoken = \"t\"\n", `account name "Bad Name"`},
		"duplicate":        {"[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\n[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\n", `duplicate account "a"`},
		"missing default":  {"default_account = \"zz\"\n[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\n", `default_account "zz"`},
		"bad team":         {"[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\nteam = \"../x\"\n", `account "a" team`},
		"same team":        {"[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\nteam = \"corp\"\n[[accounts]]\nname = \"b\"\nserver_url = \"u2\"\ntoken = \"t2\"\nteam = \"corp\"\n", "accounts a and b both use team corp; tamx can't tell their letters apart"},
		"legacy and multi": {"server_url = \"u\"\ntoken = \"t\"\n[[accounts]]\nname = \"a\"\nserver_url = \"u\"\ntoken = \"t\"\n", "both"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeRaw(t, tc.body))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error: got %v, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestClientAccount(t *testing.T) {
	c := Client{DefaultAccount: "work", Accounts: []Account{{Name: "home"}, {Name: "work"}}}
	if a, err := c.Account(""); err != nil || a.Name != "work" {
		t.Fatalf("default: got %+v, %v", a, err)
	}
	if a, err := c.Account("home"); err != nil || a.Name != "home" {
		t.Fatalf("by name: got %+v, %v", a, err)
	}
	if _, err := c.Account("nope"); err == nil || !strings.Contains(err.Error(), `no account "nope"`) {
		t.Fatalf("unknown: got %v", err)
	}
	if _, err := (&Client{}).Account(""); err == nil || !strings.Contains(err.Error(), "tamx login") {
		t.Fatalf("empty: got %v", err)
	}
}

func TestReadKeepsFileValues(t *testing.T) {
	path := writeRaw(t, "inbox_dir = \"~/in\"\nserver_url = \"u\"\ntoken = \"t\"\n")
	got, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.InboxDir != "~/in" || got.Machine != "" || len(got.Accounts) != 1 {
		t.Fatalf("Read must not expand or default: %+v", got)
	}
}

func TestTeamOwner(t *testing.T) {
	c := Client{Accounts: []Account{{Name: "a", Team: "corp"}, {Name: "b"}}}
	if got := c.TeamOwner("corp", "b"); got != "a" {
		t.Fatalf("TeamOwner: got %q, want a", got)
	}
	if got := c.TeamOwner("corp", "a"); got != "" {
		t.Fatalf("TeamOwner of its own account: got %q", got)
	}
	if got := c.TeamOwner("", "x"); got != "" {
		t.Fatalf("empty team: got %q", got)
	}
}

func TestSaveRefusesTwoAccountsOfOneTeam(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	err := Save(path, Client{Accounts: []Account{{Name: "a", Team: "corp"}, {Name: "b", Team: "corp"}}})
	if err == nil || !strings.Contains(err.Error(), "both use team corp") {
		t.Fatalf("Save: got %v", err)
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("an invalid config must not be written")
	}
}
