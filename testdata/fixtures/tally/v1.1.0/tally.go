// Package tally counts events. Fixture module for semver-drift tests.
package tally

// Counter counts events.
type Counter struct {
	n int64
}

// New returns a counter at zero.
func New() *Counter { return &Counter{} }

// Add adds d to the count. The parameter is now an int64.
func (c *Counter) Add(d int64) { c.n = clamp(c.n + d) }

// Value returns the count.
func (c *Counter) Value() int { return int(c.n) }

// Reset sets the count back to zero.
func (c *Counter) Reset() { c.n = 0 }

// Sum returns the total of several counters.
func Sum(cs ...*Counter) int {
	t := 0
	for _, c := range cs {
		t += c.Value()
	}
	return t
}

// clamp keeps the count from going negative.
func clamp(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}
