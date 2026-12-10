# Fixture modules: example.com/meter and example.com/app

Two releases of a tiny dependency (`meter`) and a project that uses it
(`app`), used to check `internal/impact` and the `impact` command.
Synthetic, written for this repo. `app/go.mod` requires
`example.com/meter v1.0.0` and points it at `../meter/v1.0.0` with a
`replace`, so loading the app needs no network. The tests serve both
releases from a fake module proxy for the diff.

Changes from v1.0.0 to v1.1.0 and what `app/main.go` does with each:

| Symbol | Change | Breaking? | Used by the app | Reported at |
|---|---|---|---|---|
| `Parse` | gained a `strict bool` parameter | yes | `meter.Parse("12.5 kWh")` | main.go:15:18 |
| `Format` | unchanged | no | `meter.Format(r)` | not reported (line 19) |
| `Reading.Scale` | removed (`Times` added instead) | yes | `double := r.Scale`, a method value | main.go:20:14 |
| `Base.Label` | removed | yes | `s.Label()` on a `Sensor`, promoted through the embedded `Base` | main.go:23:16 |
| `Source` | interface gained `Close` | yes | the app's `fixed` type is assigned to a `meter.Source` | main.go:24:16 |
| `Source.Read` | unchanged | no | `src.Read()` | not reported (line 25) |
| `Max` | removed | yes | never used | listed as not used here |
| `Reading.At`, `Reading.Times` | added | no | | not reported |

Checked against the compiler: with the `require` and `replace` moved to
v1.1.0, `go build` in a copy of `app` fails at exactly these four lines:

```
./main.go:15:24: not enough arguments in call to meter.Parse
./main.go:20:14: r.Scale undefined (type meter.Reading has no field or method Scale)
./main.go:23:16: s.Label undefined (type meter.Sensor has no field or method Label)
./main.go:24:25: cannot use fixed{…} (value of type fixed) as meter.Source value in variable declaration: fixed does not implement meter.Source (missing method Close)
```

The columns differ on lines 15 and 24: the tool points at the symbol
(`Parse`, `Source`), the compiler at the argument list and the value.
apidiff reports the `Label` removal three times (on `Base` and on the
method sets of `Sensor` and `*Sensor`); impact counts it once.
