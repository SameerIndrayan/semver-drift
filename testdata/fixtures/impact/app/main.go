// command app is the consumer in the impact fixture
package main

import (
	"fmt"

	"example.com/meter"
)

type fixed struct{ r meter.Reading }

func (f fixed) Read() (meter.Reading, error) { return f.r, nil }

func main() {
	r, err := meter.Parse("12.5 kWh")
	if err != nil {
		panic(err)
	}
	fmt.Println(meter.Format(r))
	double := r.Scale
	fmt.Println(double(2).Value)
	s := meter.Sensor{Port: 1}
	fmt.Println(s.Label())
	var src meter.Source = fixed{r}
	fmt.Println(src.Read())
}
