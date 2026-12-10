// package meter is the dependency in the impact fixture release v1.1.0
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
	At    int64 // added compatible
}

// parse reads "12.5 kWh" strict rejects a missing unit the new parameter breaks callers
func Parse(s string, strict bool) (Reading, error) {
	num, unit, _ := strings.Cut(s, " ")
	if strict && unit == "" {
		return Reading{}, fmt.Errorf("no unit in %q", s)
	}
	v, err := strconv.ParseFloat(num, 64)
	return Reading{Value: v, Unit: unit}, err
}

// format writes a reading back as text unchanged
func Format(r Reading) string { return fmt.Sprintf("%g %s", r.Value, r.Unit) }

// scale is gone times replaces it

// times multiplies the value
func (r Reading) Times(f float64) Reading { return Reading{Value: r.Value * f, Unit: r.Unit} }

// base names a device
type Base struct{ ID string }

// label was removed from base

// sensor is a device that embeds base
type Sensor struct {
	Base
	Port int
}

// source produces readings it gained close
type Source interface {
	Read() (Reading, error)
	Close() error
}

// max was removed nothing in the app uses it
