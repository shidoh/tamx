package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPSwitchesDefaultOnWhenAbsent(t *testing.T) {
	// Arrange
	path := writeRaw(t, "[[accounts]]\nname = \"default\"\nserver_url = \"https://x\"\ntoken = \"t\"\n")

	// Act
	c, err := Read(path)

	// Assert
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !c.MCPAttachmentsOn() || !c.MCPRulesOn() || !c.MCPMailHintOn() {
		t.Fatalf("absent switches must be on: attachments=%v rules=%v mail hint=%v", c.MCPAttachmentsOn(), c.MCPRulesOn(), c.MCPMailHintOn())
	}
}

func TestMCPSwitchesReadFalse(t *testing.T) {
	// Arrange
	path := writeRaw(t, "mcp_attachments = false\nmcp_rules = false\nmcp_mail_hint = false\n\n[[accounts]]\nname = \"default\"\nserver_url = \"https://x\"\ntoken = \"t\"\n")

	// Act
	c, err := Read(path)

	// Assert
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if c.MCPAttachmentsOn() || c.MCPRulesOn() || c.MCPMailHintOn() {
		t.Fatalf("switches set to false must be off: attachments=%v rules=%v mail hint=%v", c.MCPAttachmentsOn(), c.MCPRulesOn(), c.MCPMailHintOn())
	}
}

func TestSaveOmitsUnsetMCPSwitches(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "config.toml")

	// Act
	if err := Save(path, one("https://x", "t")); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Assert
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "mcp_") {
		t.Fatalf("unset switches written:\n%s", raw)
	}
}

func TestSaveKeepsMCPSwitchesSetToFalse(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), "config.toml")
	off := false
	c := one("https://x", "t")
	c.MCPAttachments, c.MCPRules, c.MCPMailHint = &off, &off, &off

	// Act
	if err := Save(path, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)

	// Assert
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.MCPAttachmentsOn() || got.MCPRulesOn() || got.MCPMailHintOn() {
		t.Fatalf("switches lost on round trip: attachments=%v rules=%v mail hint=%v", got.MCPAttachmentsOn(), got.MCPRulesOn(), got.MCPMailHintOn())
	}
}
