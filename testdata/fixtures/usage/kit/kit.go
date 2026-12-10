// Package kit is the dependency in the usage fixture.
package kit

import "example.com/kit/clock"

// Base is meant to be embedded.
type Base struct {
	ID int
}

// Hello is promoted to every type that embeds Base.
func (b *Base) Hello() string { return "hi" }

// Server embeds Base, so Hello and ID are promoted.
type Server struct {
	Base
	Addr string
}

// NewServer makes a Server.
func NewServer(addr string) *Server { return &Server{Addr: addr} }

// Start starts the server.
func (s *Server) Start() error { return nil }

// Stop stops the server.
func (s *Server) Stop() error { return nil }

// Box holds one value of any type.
type Box[T any] struct {
	Val T
}

// Get returns the value.
func (b Box[T]) Get() T { return b.Val }

// Map applies f to every element.
func Map[T, U any](xs []T, f func(T) U) []U {
	out := make([]U, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// Handle is the old name of Server, kept as an alias.
type Handle = Server

// IntBox is an alias of an instantiated generic type.
type IntBox = Box[int]

// Clock is an alias of a type in another package.
type Clock = clock.Clock

// Unused is never referenced by the app.
func Unused() {}
