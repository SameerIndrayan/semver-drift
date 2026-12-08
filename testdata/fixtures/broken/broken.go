// Package broken does not type-check: it is a synthetic fixture for the
// "unknown, never compatible" rule.
package broken

// Answer returns an undefined name.
func Answer() int { return undefinedName }
