package config

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func setHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("LocalAppData", "")
	return home
}

func TestSaveLoadRoundTrip(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "nested", "config.toml")
	want := Client{
		Accounts:    []Account{{Name: "default", ServerURL: "https://tamx.example.test", Token: "abc_DEF-123", Team: "corp"}},
		InboxDir:    "/var/tamx/inbox",
		AllowedDirs: []string{"/work/a", "/work/b"},
	}

	// Act
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.Accounts) != 1 || got.Accounts[0] != want.Accounts[0] || got.InboxDir != want.InboxDir || got.DefaultAccount != "default" {
		t.Fatalf("scalar fields: got %+v, want %+v", got, want)
	}
	if len(got.AllowedDirs) != len(want.AllowedDirs) {
		t.Fatalf("AllowedDirs: got %v, want %v", got.AllowedDirs, want.AllowedDirs)
	}
	for i := range want.AllowedDirs {
		if got.AllowedDirs[i] != want.AllowedDirs[i] {
			t.Fatalf("AllowedDirs[%d]: got %q, want %q", i, got.AllowedDirs[i], want.AllowedDirs[i])
		}
	}
}

func TestSaveLeavesNoTempFilesBehind(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")

	// Act
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Assert
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "config.toml" {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("dir contents: got %v, want only config.toml", names)
	}
}

func TestSaveWritesFileWith0600(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file permission bits are not enforced on Windows")
	}
	// Arrange
	path := filepath.Join(t.TempDir(), "config.toml")

	// Act
	if err := Save(path, one("https://x", "secret")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Assert
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("file perm: got %o, want 600", perm)
	}
}

func TestSaveReplacesExistingFile(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "old")); err != nil {
		t.Fatalf("first Save: %v", err)
	}

	// Act
	if err := Save(path, one("https://x", "new")); err != nil {
		t.Fatalf("second Save: %v", err)
	}

	// Assert
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Accounts[0].Token != "new" {
		t.Fatalf("Token: got %q, want %q", got.Accounts[0].Token, "new")
	}
}

func TestLoadMissingFileReturnsErrNotConfigured(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "absent.toml")

	// Act
	_, err := Load(path)

	// Assert
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("error: got %v, want ErrNotConfigured", err)
	}
	if !strings.Contains(err.Error(), `run "tamx login" first`) {
		t.Fatalf("message %q does not tell the user to run tamx login", err.Error())
	}
}

func TestLoadExpandsTildeInPaths(t *testing.T) {
	// Arrange
	home := setHome(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, Client{
		InboxDir:    "~/mail/in",
		AllowedDirs: []string{"~/projects", "/abs/dir", "~"},
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Act
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(home, "mail", "in"); got.InboxDir != want {
		t.Fatalf("InboxDir: got %q, want %q", got.InboxDir, want)
	}
	wantDirs := []string{filepath.Join(home, "projects"), "/abs/dir", home}
	for i, want := range wantDirs {
		if got.AllowedDirs[i] != want {
			t.Fatalf("AllowedDirs[%d]: got %q, want %q", i, got.AllowedDirs[i], want)
		}
	}
}

func TestLoadDefaultsInboxDirWhenEmpty(t *testing.T) {
	// Arrange
	home := setHome(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Act
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := defaultInboxFor(home); got.InboxDir != want {
		t.Fatalf("InboxDir: got %q, want %q", got.InboxDir, want)
	}
	if _, err := os.Stat(filepath.Join(home, "tamx")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Load must not create ~/tamx: stat err %v", err)
	}
}

// defaultInboxFor is the expected default inbox under home with no XDG_DATA_HOME or LocalAppData.
func defaultInboxFor(home string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(home, "AppData", "Local", "tamx", "inbox")
	}
	return filepath.Join(home, ".local", "share", "tamx", "inbox")
}

func TestLoadDefaultInboxFollowsDataDirEnv(t *testing.T) {
	// Arrange
	setHome(t)
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LocalAppData", data)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Act
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(data, "tamx", "inbox"); got.InboxDir != want {
		t.Fatalf("InboxDir: got %q, want %q", got.InboxDir, want)
	}
}

func TestDraftsDirIsBesideTheDefaultInbox(t *testing.T) {
	home := setHome(t)
	got, err := DraftsDir()
	if want := filepath.Join(filepath.Dir(defaultInboxFor(home)), "drafts"); err != nil || got != want {
		t.Fatalf("DraftsDir: got %q, %v, want %q", got, err, want)
	}

	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("LocalAppData", data)
	got, err = DraftsDir()
	if want := filepath.Join(data, "tamx", "drafts"); err != nil || got != want {
		t.Fatalf("DraftsDir: got %q, %v, want %q", got, err, want)
	}
}

func TestLoadIgnoresRelativeDataDirEnv(t *testing.T) {
	// Arrange
	home := setHome(t)
	t.Setenv("XDG_DATA_HOME", "rel/data")
	t.Setenv("LocalAppData", "rel/data")
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Act
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := defaultInboxFor(home); got.InboxDir != want {
		t.Fatalf("InboxDir: got %q, want %q", got.InboxDir, want)
	}
}

func TestLoadKeepsLegacyInboxWhenItExists(t *testing.T) {
	// Arrange
	home := setHome(t)
	legacy := filepath.Join(home, "tamx", "inbox")
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Act
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.InboxDir != legacy {
		t.Fatalf("InboxDir: got %q, want the existing %q", got.InboxDir, legacy)
	}
}

func TestSaveStoresPathsAsGiven(t *testing.T) {
	// Arrange
	setHome(t)
	path := filepath.Join(t.TempDir(), "config.toml")

	// Act
	if err := Save(path, Client{InboxDir: "~/inbox", AllowedDirs: []string{"~/p"}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Assert
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(raw), `"~/inbox"`) || !strings.Contains(string(raw), `"~/p"`) {
		t.Fatalf("file does not keep ~ paths as given:\n%s", raw)
	}
}

func TestPathUsesTamxConfigEnv(t *testing.T) {
	// Arrange
	want := filepath.Join(t.TempDir(), "custom.toml")
	t.Setenv("TAMX_CONFIG", want)

	// Act
	got, err := Path()

	// Assert
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if got != want {
		t.Fatalf("Path: got %q, want %q", got, want)
	}
}

func TestPathDefaultsToUserConfigDir(t *testing.T) {
	// Arrange
	t.Setenv("TAMX_CONFIG", "")
	if err := os.Unsetenv("TAMX_CONFIG"); err != nil {
		t.Fatalf("Unsetenv: %v", err)
	}
	base, err := os.UserConfigDir()
	if err != nil {
		t.Skipf("no user config dir on this system: %v", err)
	}
	want := filepath.Join(base, "tamx", "config.toml")

	// Act
	got, err := Path()

	// Assert
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if got != want {
		t.Fatalf("Path: got %q, want %q", got, want)
	}
}

func TestLoadMalformedFileReturnsError(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("server_url = [unclosed"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Act
	_, err := Load(path)

	// Assert
	if err == nil {
		t.Fatal("Load of malformed TOML: got nil error")
	}
	if errors.Is(err, ErrNotConfigured) {
		t.Fatalf("malformed file reported as not configured: %v", err)
	}
}

func TestSaveFailsWhenParentIsAFile(t *testing.T) {
	// Arrange
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Act
	err := Save(filepath.Join(blocker, "config.toml"), Client{})

	// Assert
	if err == nil {
		t.Fatal("Save under a regular file: got nil error")
	}
}

func TestSaveFailsWhenTargetIsDirectory(t *testing.T) {
	// Arrange
	target := filepath.Join(t.TempDir(), "config.toml")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	// Act
	err := Save(target, one("https://x", "x"))

	// Assert
	if err == nil {
		t.Fatal("Save over a directory: got nil error")
	}
	entries, rerr := os.ReadDir(filepath.Dir(target))
	if rerr != nil {
		t.Fatalf("ReadDir: %v", rerr)
	}
	for _, e := range entries {
		if e.Name() != "config.toml" {
			t.Fatalf("temp file left behind after failed rename: %s", e.Name())
		}
	}
}

func TestLoadDefaultsMachineToShortHostname(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, one("https://x", "")); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want, err := DefaultMachine()
	if err != nil {
		t.Fatalf("DefaultMachine: %v", err)
	}
	if got.Machine != want || want == "" {
		t.Fatalf("Machine: got %q, want %q", got.Machine, want)
	}

	if err := Save(path, Client{Accounts: one("https://x", "").Accounts, Machine: "laptop"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, err = Load(path); err != nil || got.Machine != "laptop" {
		t.Fatalf("Machine: got %q, %v; want laptop", got.Machine, err)
	}
}

func TestDefaultMachine(t *testing.T) {
	for host, want := range map[string]string{
		"MacBook-Pro.local": "macbook-pro", "srv": "srv", "": "", "my_box": "my-box",
		"runner-" + strings.Repeat("x", 40) + ".cluster.local": "runner-" + strings.Repeat("x", 25),
	} {
		if got := shortHost(host); got != want {
			t.Fatalf("shortHost(%q) = %q, want %q", host, got, want)
		}
	}
}

func TestLoadExpandsTildeInCAFile(t *testing.T) {
	home := setHome(t)
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := Save(path, Client{Accounts: []Account{
		{Name: "work", ServerURL: "https://tamx.example.com", Token: "x", CAFile: "~/certs/ca.pem"},
		{Name: "home", ServerURL: "https://tamx.example.org", Token: "y"},
	}}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(home, "certs", "ca.pem"); got.Accounts[0].CAFile != want {
		t.Fatalf("CAFile: got %q, want %q", got.Accounts[0].CAFile, want)
	}
	if got.Accounts[1].CAFile != "" {
		t.Fatalf("CAFile of an account without one: got %q", got.Accounts[1].CAFile)
	}
	raw, err := Read(path)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if raw.Accounts[0].CAFile != "~/certs/ca.pem" {
		t.Fatalf("Read must keep ca_file as written, got %q", raw.Accounts[0].CAFile)
	}
}
