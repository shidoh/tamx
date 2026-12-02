package mcpserver_test

import (
	"os"
	"testing"
	"time"
)

// testZone is the reader's time zone in these tests: not UTC and not a whole hour off, so a time
// shown in UTC instead of the reader's zone fails whatever zone the machine runs in.
var testZone = time.FixedZone("UTC+05:30", 5*3600+30*60)

// TestMain sets the zone before any test starts a goroutine that reads time.Local.
func TestMain(m *testing.M) {
	time.Local = testZone
	os.Exit(m.Run())
}
