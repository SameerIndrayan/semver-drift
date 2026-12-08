// Package tally counts events. Fixture module for semver-drift tests.
package tally

// Counter counts events.
type Counter struct {
	n int
}

// New returns a counter at zero.
func New() *Counter { return &Counter{} }

// Add adds d to the count.
func (c *Counter) Add(d int) { c.n = clamp(c.n + d) }

// Value returns the count.
func (c *Counter) Value() int { return c.n }

// clamp keeps the count from going negative.
func clamp(n int) int {
	if n < 0 {
		return 0
	}
	return n
}
