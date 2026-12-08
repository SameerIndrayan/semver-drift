// Package shapes is a fixture module for semver-drift tests.
package shapes

import "example.com/shapes/internal/calc"

// Shape has an area.
type Shape interface {
	Area() float64
}

// Rect is a rectangle.
type Rect struct {
	W, H float64
}

// Area implements Shape.
func (r Rect) Area() float64 { return calc.Mul(r.W, r.H) }

// Circle is a circle.
type Circle struct {
	R float64
}

// Area implements Shape.
func (c Circle) Area() float64 { return 3.14159 * c.R * c.R }

// Scale multiplies a shape's area by f.
func Scale(s Shape, f int) float64 { return s.Area() * float64(f) }

// Legacy is kept for old callers.
func Legacy() string { return "legacy" }

// Version reports the fixture version.
func Version() string { return "1" }
