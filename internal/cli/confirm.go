package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// readYes reads one answer line: only "y" or "yes" agree; no answer declines.
func readYes(r io.Reader) (bool, error) {
	answer, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading the answer: %w", err)
	}
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true, nil
	}
	return false, nil
}
