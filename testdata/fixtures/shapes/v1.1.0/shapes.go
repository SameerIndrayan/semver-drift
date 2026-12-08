// Package shapes is a fixture module for semver-drift tests.
package shapes

import "example.com/shapes/internal/calc"

// Shape has an area and a perimeter.
type Shape interface {
	Area() float64
	Perimeter() float64
}

// Rect is a rectangle.
type Rect struct {
	W, H  float64
	Label string
}

// Area implements Shape.
func (r Rect) Area() float64 { return calc.Mul(r.W, r.H) }

// Perimeter implements Shape.
func (r Rect) Perimeter() float64 { return 2 * (r.W + r.H) }

// Disc is a circle (renamed from Circle).
type Disc struct {
	R float64
}

// Area implements Shape.
func (d Disc) Area() float64 { return 3.14159 * d.R * d.R }

// Perimeter implements Shape.
func (d Disc) Perimeter() float64 { return 2 * 3.14159 * d.R }

// Scale multiplies a shape's area by f.
func Scale(s Shape, f float64) float64 { return s.Area() * f }

// NewSquare returns a square.
func NewSquare(side float64) Rect { return Rect{W: side, H: side} }

// Version reports the fixture version.
func Version() string { return "1" }
