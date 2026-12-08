// Package tally counts events. Fixture module for semver-drift tests.
package tally

// Counter counts events.
type Counter struct {
	n int
}

// New returns a counter at zero.
func New() *Counter { return &Counter{} }

// Add adds d to the count.
func (c *Counter) Add(d int) { c.n -= d } // bug: subtracts

// Value returns the count.
func (c *Counter) Value() int { return c.n }
