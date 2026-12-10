# Fixture modules: example.com/kit and example.com/app

A tiny dependency (`kit`) and a project that uses it (`app`), used to check
`internal/usage` against a list of references worked out by hand.
Synthetic, written for this repo. `app/go.mod` points at `../kit` with a
`replace`, so loading it needs no network.

What `app` does with `kit`, and the symbol each line must resolve to:

| Where | Code | Defining symbol | Shape |
|---|---|---|---|
| main.go:13 | `kit.Base` in a local struct | `kit.Base` | embedded type |
| main.go:18 | `s.Hello()` on `*kit.Server` | `kit.Base.Hello`, plus `kit.Server.Base` | method promoted through an embedded field |
| main.go:18 | `s.ID` | `kit.Base.ID`, plus `kit.Server.Base` | field promoted through an embedded field |
| main.go:19 | `start := s.Start` | `kit.Server.Start` | method value |
| main.go:21 | `(*kit.Server).Stop` | `kit.Server`, `kit.Server.Stop` | method expression |
| main.go:25 | `l.Hello()` on the app's own type | `kit.Base.Hello` | promoted through the app's embedding |
| main.go:27-28 | `kit.Box[string]{Val: "x"}`, `b.Get()` | `kit.Box`, `kit.Box.Val`, `kit.Box.Get` | generic type instance |
| main.go:29 | `kit.Map([]int{1, 2}, strconv.Itoa)` | `kit.Map` with `[int, string]` inferred | generic function |
| main.go:32 | `*kit.Handle` | `kit.Server` | alias of a type |
| main.go:33 | `kit.IntBox` | `kit.Box` with `[int]` | alias of a generic instance |
| main.go:35-36 | `kit.Clock`, `c.Now()` | `kit/clock.Clock`, `kit/clock.Clock.Now` | alias into another package |
| store/store.go:8 | `kit.Map(...)` | `kit.Map` with `[int, int]` | second package of the app |
| main_test.go:10 | `kit.NewServer("").Stop()` | `kit.NewServer`, `kit.Server.Stop` | only with tests included |

`kit.Unused` is never referenced and must not appear. Standard library
calls (`fmt.Println`, `strconv.Itoa`) and the app's own `store.Count` are
not dependency symbols and must not appear either. The exact columns are
in `internal/usage/usage_test.go`.
