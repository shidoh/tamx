package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The thread can be gone between reading its letter and listing it (deleted meanwhile).
func TestHumanThreadOfNoLetters(t *testing.T) {
	require.Equal(t, "No messages.", formatHumanThread(nil, nil, false, "acme", outputMode{Human: true}, time.Now(), 80))
}
