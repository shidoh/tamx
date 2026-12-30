package mcpserver

import "time"

var CleanForTest = clean

// WithMailHintEvery is WithMailHint with another time between two checks for new letters.
func WithMailHintEvery(d time.Duration) Option {
	return func(o *options) { o.mailHint, o.hintEvery = true, d }
}
