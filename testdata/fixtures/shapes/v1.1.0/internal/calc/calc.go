// Package calc is internal to the fixture module.
package calc

// Mul multiplies any number of factors.
func Mul(xs ...float64) float64 {
	p := 1.0
	for _, x := range xs {
		p *= x
	}
	return p
}
