# Fixture module: example.com/shapes

Two hand-written releases of a tiny module, used to check the API diff
against a change list worked out by hand. Synthetic, written for this repo.

Changes from v1.0.0 to v1.1.0 (a minor step, so only additions are allowed):

| Symbol | Change | Breaking? | Why |
|---|---|---|---|
| `Legacy` | function removed | yes | callers no longer compile |
| `Scale` | parameter `f` changed from `int` to `float64` | yes | `Scale(s, 2*n)` with an `int n` stops compiling |
| `Shape` | interface gained method `Perimeter` | yes | user types that implement `Shape` no longer do |
| `Rect` | struct gained field `Label` | no | keyed literals and field access still work |
| `Circle` | renamed to `Disc` | yes (removal) | the old name is gone; `Disc` counts as an addition |
| `NewSquare` | function added | no | additions are allowed in a minor release |
| `units.Pi` | untyped constant became `float64` | yes | `var x float32 = units.Pi` stops compiling |
| `Version`, `units.Meter` | unchanged | no | |
| `internal/calc` | changed, but internal | not reported | other modules cannot import it |
