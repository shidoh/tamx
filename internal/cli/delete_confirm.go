package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// hasPositions reports whether any letter argument is a position in the last listing.
func hasPositions(args []string) bool {
	for _, arg := range args {
		if !isLetterNumber(arg) {
			return true
		}
	}
	return false
}

// everyoneItems names the letters the arguments select: a position by its letter number and
// position ("acme#57 (position 3)"), a letter number as given.
func (s session) everyoneItems(args []string) ([]string, error) {
	list := s.lastList()
	var items []string
	for _, arg := range args {
		if isLetterNumber(arg) {
			items = append(items, arg)
			continue
		}
		from, to, _, err := parsePositions(arg)
		if err != nil {
			return nil, err
		}
		ls, err := list.letters(from, to)
		if err != nil {
			return nil, err
		}
		for i, l := range ls {
			items = append(items, fmt.Sprintf("%s (position %d)", refOf(l), from+i))
		}
	}
	return items, nil
}

// confirmEveryone asks before deleting for everyone letters given by positions: a position taken
// from a stale or another caller's listing would delete the wrong letter for the whole team. It
// reports whether to go on; without a terminal to ask on it refuses unless --yes was given.
func (d Deps) confirmEveryone(cmd *cobra.Command, s session, args []string) (bool, error) {
	items, err := s.everyoneItems(args)
	if err != nil {
		return false, err
	}
	if !d.stdinIsTerminal() {
		return false, fmt.Errorf("deleting for everyone by position asks first, and stdin is not a terminal: "+
			"pass --yes to delete %s for everyone, or give letter numbers (e.g. corp#57) instead of positions",
			strings.Join(items, ", "))
	}
	if err := promptEveryone(cmd.ErrOrStderr(), items, args); err != nil {
		return false, err
	}
	return readYes(cmd.InOrStdin())
}

func promptEveryone(w io.Writer, items, args []string) error {
	var b strings.Builder
	b.WriteString("To delete for everyone:\n")
	for _, it := range items {
		b.WriteString("  " + it + "\n")
	}
	fmt.Fprintf(&b, "Delete %s for everyone? [y/N] ", howMany(items, args))
	_, err := io.WriteString(w, b.String())
	return err
}

// howMany counts the letters; a range of letter numbers covers an unknown number of them.
func howMany(items, args []string) string {
	for _, arg := range args {
		if isLetterNumber(arg) && strings.Contains(arg, "-") {
			return "these letters"
		}
	}
	if len(items) == 1 {
		return "1 letter"
	}
	return fmt.Sprintf("%d letters", len(items))
}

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
