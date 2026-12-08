package cli

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// The thread can be gone between reading its letter and listing it (deleted meanwhile).
func TestHumanThreadOfNoLetters(t *testing.T) {
	text, listed := formatHumanThread(nil, nil, outputMode{Human: true}, time.Now(), 80)
	require.Equal(t, "No messages.", text)
	require.Empty(t, listed)
}
