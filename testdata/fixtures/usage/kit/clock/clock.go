// Package clock is where kit.Clock is really defined.
package clock

// Clock reads a fixed time.
type Clock struct{}

// Now returns the fixed time.
func (Clock) Now() int64 { return 42 }
