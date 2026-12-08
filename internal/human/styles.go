package human

import "charm.land/lipgloss/v2"

// Basic ANSI colours, so the terminal's own theme decides the shade.
const (
	colorCyan   = "6"
	colorYellow = "3"
)

// Styles colour the rows. PlainStyles leave the text as it is: the marks (● unread, "you →"
// outgoing) carry the meaning without colour.
type Styles struct {
	Unread, Outgoing, Request, Closed, Selected, Label lipgloss.Style
}

// NewStyles are the colours of a terminal that shows them.
func NewStyles() Styles {
	return Styles{
		Unread:   lipgloss.NewStyle().Bold(true),
		Outgoing: lipgloss.NewStyle().Foreground(lipgloss.Color(colorCyan)),
		Request:  lipgloss.NewStyle().Foreground(lipgloss.Color(colorYellow)),
		Closed:   lipgloss.NewStyle().Faint(true),
		Selected: lipgloss.NewStyle().Reverse(true),
		Label:    lipgloss.NewStyle().Faint(true),
	}
}

// PlainStyles change nothing.
func PlainStyles() Styles {
	s := lipgloss.NewStyle()
	return Styles{Unread: s, Outgoing: s, Request: s, Closed: s, Selected: s, Label: s}
}
