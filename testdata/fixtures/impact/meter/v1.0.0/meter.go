// package meter is the dependency in the impact fixture release v1.0.0
package meter

import (
	"fmt"
	"strconv"
	"strings"
)

// reading is one measured value
type Reading struct {
	Value float64
	Unit  string
}

// parse reads "12.5 kWh"
func Parse(s string) (Reading, error) {
	num, unit, _ := strings.Cut(s, " ")
	v, err := strconv.ParseFloat(num, 64)
	return Reading{Value: v, Unit: unit}, err
}

// format writes a reading back as text
func Format(r Reading) string { return fmt.Sprintf("%g %s", r.Value, r.Unit) }

// scale multiplies the value
func (r Reading) Scale(f float64) Reading { return Reading{r.Value * f, r.Unit} }

// base names a device
type Base struct{ ID string }

// label gives the device name
func (b Base) Label() string { return "meter " + b.ID }

// sensor is a device that embeds base
type Sensor struct {
	Base
	Port int
}

// source produces readings
type Source interface {
	Read() (Reading, error)
}

// max gives the larger reading
func Max(a, b Reading) Reading {
	if a.Value > b.Value {
		return a
	}
	return b
}
