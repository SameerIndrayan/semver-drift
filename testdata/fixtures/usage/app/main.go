// Command app is the consumer in the usage fixture.
package main

import (
	"fmt"
	"strconv"

	"example.com/app/store"
	"example.com/kit"
)

type local struct {
	kit.Base
}

func main() {
	s := kit.NewServer(":80")
	fmt.Println(s.Hello(), s.ID)
	start := s.Start
	_ = start()
	stop := (*kit.Server).Stop
	_ = stop(s)

	var l local
	fmt.Println(l.Hello())

	b := kit.Box[string]{Val: "x"}
	fmt.Println(b.Get())
	strs := kit.Map([]int{1, 2}, strconv.Itoa)
	fmt.Println(strs, store.Count())

	var h *kit.Handle = s
	var ib kit.IntBox
	fmt.Println(h.Addr, ib.Get())
	var c kit.Clock
	fmt.Println(c.Now())
}
