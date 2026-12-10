module github.com/SameerIndrayan/semver-drift

go 1.23

// apidiff at this version panics on *types.Alias nodes, which go/types
// creates by default from Go 1.23. Keep aliases resolved to their targets.
godebug gotypesalias=0

require (
	golang.org/x/exp v0.0.0-20241217172543-b2144cdd0a67
	golang.org/x/mod v0.22.0
	golang.org/x/tools v0.28.0
	gopkg.in/yaml.v3 v3.0.1
)

require golang.org/x/sync v0.10.0 // indirect
