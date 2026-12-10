// Package store is part of the app module, so nothing here is a dependency.
package store

import "example.com/kit"

// Count uses kit.Map once more, from a second package.
func Count() int {
	return len(kit.Map([]int{1}, func(i int) int { return i }))
}
