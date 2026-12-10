package main

import (
	"testing"

	"example.com/kit"
)

func TestServer(t *testing.T) {
	if err := kit.NewServer("").Stop(); err != nil {
		t.Fatal(err)
	}
}
