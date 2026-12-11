# A worked example you can check by hand

This page follows one upgrade through every step of semver-drift: the
diff, the semver verdict, the usage list, the impact join, the compiler
check and the scoring. The code is small enough to read in a few minutes,
so you can redo each step with a pencil and compare your answer with what
the tool printed. The method behind each step is in
[HOW_IT_WORKS.md](HOW_IT_WORKS.md); this page is the same method on a
single case.

The example is the fixture in `testdata/fixtures/impact`, written for this
repo (it is not a real library):

- `meter/v1.0.0/meter.go` and `meter/v1.1.0/meter.go`: two releases of a
  tiny dependency, `example.com/meter`.
- `app/main.go`: a 26-line program that uses `meter` v1.0.0.

The question: if `app` upgrades `meter` from v1.0.0 to v1.1.0, which of
its lines stop compiling?

Every output block below is what the tool printed. To print them yourself:

```
go test ./cmd/semver-drift -run TestWorkedExample -count=1 -v
```

The test serves the two `meter` releases from a local fake module proxy
(no network) and fails if any output block on this page no longer matches
the real output, so the page cannot drift from the code.

## Step 1. What changed between the two releases?

Put the two `meter.go` files side by side. The exported names, and what
happened to each:

| Name | v1.0.0 | v1.1.0 | Change |
|---|---|---|---|
| `Reading` | struct `{Value, Unit}` | struct `{Value, Unit, At}` | field `At` added |
| `Parse` | `func(string) (Reading, error)` | `func(string, bool) (Reading, error)` | parameter added |
| `Format` | `func(Reading) string` | same | none |
| `Reading.Scale` | method | gone | removed |
| `Reading.Times` | not there | method | added |
| `Base` | struct `{ID}` | same | none |
| `Base.Label` | method | gone | removed |
| `Sensor` | struct embedding `Base`, plus `Port` | same | none |
| `Source` | interface `{Read}` | interface `{Read, Close}` | method `Close` added |
| `Max` | function | gone | removed |

Now sort each change with one question: could code that compiled
against v1.0.0 fail to compile against v1.1.0?

- **Removed** (`Scale`, `Label`, `Max`): yes, any use of the name fails.
- **Parameter added** (`Parse`): yes, every call with one argument fails.
- **Method added to an interface** (`Source.Close`): yes. Any type outside
  `meter` that implemented `Source` with only `Read` no longer
  implements it.
- **Field added to a struct** (`Reading.At`): no, as long as callers use
  field names in composite literals (Go's compatibility rules assume
  they do).
- **New method on a struct** (`Reading.Times`): no.

So by hand: **5 incompatible changes** (`Parse`, `Reading.Scale`,
`Base.Label`, `Source.Close`, `Max`) and **2 compatible ones**
(`Reading.At`, `Reading.Times`).

The tool's diff (output of `semver-drift diff example.com/meter v1.0.0 v1.1.0`):

<!-- output: diff -->
```
example.com/meter v1.0.0 -> v1.1.0 (minor step): BREAKING
  semver promise broken: a minor release must not remove or change exported API
Incompatible (7):
  - Base.Label: removed
  - Base.Label, method set of *Sensor: removed
  - Base.Label, method set of Sensor: removed
  - Max: removed
  - Parse: changed from func(string) (Reading, error) to func(string, bool) (Reading, error)
  - Reading.Scale: removed
  - Source.Close: added
Compatible (2):
  - Reading.At: added
  - Reading.Times: added
```

It says 7, not 5. The two extra lines are the same removal seen from
`Sensor`: `Sensor` embeds `Base`, so `Label` was also in the method sets of
`Sensor` and `*Sensor`, and apidiff (the library that does this
comparison) lists it once per type. 7 - 2 = 5, the hand count. Step 4
counts `Label` once.

## Step 2. Was the semver promise kept?

Semantic versioning says: from v1.0.0 on, a minor release (the middle
number goes up, v1.0.0 -> v1.1.0) or a patch release (the last number goes
up) must not break code that used the old release. Below v1 (v0.x.y) there
is no promise.

Here the major version is 1 and the step is minor, so the promise applies,
and there is at least one incompatible change. Verdict: **BREAKING**, which
is the first line of the diff output. If the same changes had come in
v2.0.0, the verdict would still list them, but a major step is allowed to
break (and in Go, v2 is a different module path anyway).

## Step 3. Which `meter` names does the app use?

Read `app/main.go` and write down every identifier that refers to
something defined in `meter`, with its line and column (a tab is one
column):

<!-- output: usage -->
```
main.go:10:28  example.com/meter@v1.0.0  meter.Reading        type
main.go:12:30  example.com/meter@v1.0.0  meter.Reading        type
main.go:15:18  example.com/meter@v1.0.0  meter.Parse          func
main.go:19:20  example.com/meter@v1.0.0  meter.Format         func
main.go:20:14  example.com/meter@v1.0.0  meter.Reading.Scale  method  method value
main.go:21:24  example.com/meter@v1.0.0  meter.Reading.Value  field
main.go:22:13  example.com/meter@v1.0.0  meter.Sensor         type
main.go:22:20  example.com/meter@v1.0.0  meter.Sensor.Port    field
main.go:23:16  example.com/meter@v1.0.0  meter.Base.Label     method  promoted via Base
main.go:23:16  example.com/meter@v1.0.0  meter.Sensor.Base    field   embedded field
main.go:24:16  example.com/meter@v1.0.0  meter.Source         type
main.go:25:18  example.com/meter@v1.0.0  meter.Source.Read    method
12 references to 11 symbols of 1 module
```

Checking one row by hand: line 15 is `<tab>r, err := meter.Parse("12.5 kWh")`.
The tab is column 1, `r` is column 2, and counting on, the `P` of `Parse`
is column 18. The row says `main.go:15:18`.

Two rows need a second look, because the name written is not the name
defined:

- Line 20, `double := r.Scale`, has no parentheses. It is a *method
  value*: it takes the method without calling it. It still depends on
  `Reading.Scale` existing.
- Line 23, `s.Label()`, is called on a `Sensor`, but `Label` is defined
  on `Base`. `Sensor` gets it only because it embeds `Base` (a *promoted*
  method). So the row names `Base.Label`, and a second row at the same
  place records the embedded field `Sensor.Base` that makes it reachable.

`Reading` appears twice (lines 10 and 12), which is why there are 12
references but 11 different symbols.

## Step 4. Join the changes with the uses

This is a join of the 5 incompatible changes (step 1) with the 12
references (step 3) on the symbol name. A reference is *hit* when it names
the changed symbol. Two extra rules, both in HOW_IT_WORKS.md section 8:
a removed or changed type also hits uses of its fields and methods, and an
interface that gained a method hits the places that name the interface
(because those are where an outside type is used as that interface).

| Incompatible change | References naming it | Hit? |
|---|---|---|
| `Parse` parameter added | 15:18 | yes |
| `Reading.Scale` removed | 20:14 | yes |
| `Base.Label` removed | 23:16 | yes |
| `Source` gained `Close` | 24:16 (`var src meter.Source = fixed{r}`) | yes |
| `Max` removed | none | no, not used here |

What stays out, and why:

- `Format` (19:20) and `Source.Read` (25:18) did not change.
- `Reading` (10:28, 12:30) only gained a field, which is compatible.
- `Sensor`, `Sensor.Port` and `Sensor.Base` did not change. Removing
  `Label` from `Base` does not hit the type `Base` or the field that
  embeds it, only the method.

So by hand: **4 lines hit, by 4 of the 5 incompatible changes**, and `Max`
is the change this app does not care about. The tool (`semver-drift
impact example.com/meter@v1.1.0 testdata/fixtures/impact/app`):

<!-- output: impact -->
```
example.com/meter v1.0.0 -> v1.1.0 (minor step) in example.com/app
note: go.mod replaces example.com/meter with ../meter/v1.0.0, the diff compares the proxy releases
main.go:15:18  meter.Parse          signature-changed  changed from func(string) (Reading, error) to func(string, bool) (Reading, error)
main.go:20:14  meter.Reading.Scale  removed            method value
main.go:23:16  meter.Base.Label     removed            promoted via Base
main.go:24:16  meter.Source.Close   added              breaks only if your types implement Source
4 places in your code hit 4 of 5 incompatible changes (12 references to the module)
not used here: meter.Max
BREAKS: the upgrade changes symbols you use
```

It exits with code 1, the signal a CI job would use to stop the upgrade.
The note on the second line is there because `app/go.mod` points `meter`
at a local folder; the diff still compares the two published releases.

A raw diff would have warned about all 7 lines of step 1. Matching against
the app's own code leaves 4, and every one of them is a real break, as the
next step shows.

## Step 5. Ask the compiler

The prediction is only worth something if the compiler agrees. Copy `app`
and both `meter` folders to a scratch directory, change `v1.0.0` to
`v1.1.0` in the copied `app/go.mod` (both the `require` and the `replace`
line), and build:

```
cd scratch/app
GOPROXY=off go build -gcflags=-e -o /dev/null .
```

Before the edit the build succeeds. After it, Go 1.23.4 here printed:

```
./main.go:15:24: not enough arguments in call to meter.Parse
	have (string)
	want (string, bool)
./main.go:20:14: r.Scale undefined (type meter.Reading has no field or method Scale)
./main.go:23:16: s.Label undefined (type meter.Sensor has no field or method Label)
./main.go:24:25: cannot use fixed{…} (value of type fixed) as meter.Source value in variable declaration: fixed does not implement meter.Source (missing method Close)
```

(`-gcflags=-e` asks for every error instead of stopping after ten.) Four
errors, on lines 15, 20, 23 and 24: the same four lines as step 4. The
columns differ on two of them. The tool points at the symbol (`Parse` at
column 18, `Source` at column 16); the compiler points at the argument
list (column 24) and at the value `fixed{r}` (column 25). That is why the
evaluation matches a reported line and a compiler error by the statement
they are in, not by exact position (HOW_IT_WORKS.md section 12).

## Step 6. Score it

Each reported line is checked against the compiler:

- true positive (TP): reported, and the compiler rejects that statement
- false positive (FP): reported, but the statement compiles
- false negative (FN): the compiler rejects a statement nobody reported

Here: TP = 4 (lines 15, 20, 23, 24), FP = 0, FN = 0.

- precision = TP / (TP + FP) = 4 / 4 = 100%: every warning was right
- recall = TP / (TP + FN) = 4 / 4 = 100%: every break was warned about

Four out of four sounds perfect, but four is a tiny sample. The 95% Wilson
interval says how sure we can be. With k successes out of n, p = k / n
and z = 1.96 (so z² = 3.8415):

```
den    = 1 + z²/n
center = (p + z²/(2n)) / den
half   = (z / den) * sqrt( p(1-p)/n + z²/(4n²) )
interval = center - half  to  center + half   (kept inside 0 and 1)
```

For k = 4, n = 4 (p = 1):

```
z²/n   = 3.8415 / 4                      = 0.9604
den    = 1 + 0.9604                      = 1.9604
center = (1 + 0.9604/2) / 1.9604
       = 1.4802 / 1.9604                 = 0.7551
inner  = 1 * 0 / 4 + 3.8415 / (4 * 16)   = 0.0600
half   = (1.96 / 1.9604) * sqrt(0.0600)
       = 0.9998 * 0.2450                 = 0.2449
low    = 0.7551 - 0.2449                 = 0.5101
```

So the interval is **51.0% to 100%**. Four correct out of four is still
consistent with a tool that is right only about half the time. The usual
textbook interval, p ± 1.96 sqrt(p(1-p)/n), would give 100% ± 0 here,
which is why the project uses Wilson.

## Step 7. The same arithmetic on the real evaluation

The fixture was written to exercise the rules. The real check is in the
README section "Precision and recall against the compiler": 88 `go get`
upgrades on 17 pinned open-source projects, each built before and after.
Per upgrade, `impact` warned on 11, and 5 of those builds failed. No build
failed without a warning.

| per upgrade | build fails | builds |
|---|---:|---:|
| `impact` warns | 5 (TP) | 6 (FP) |
| `impact` silent | 0 (FN) | 77 (TN) |

5 + 6 + 0 + 77 = 88. precision = 5 / 11 = 45.5%, recall = 5 / 5 = 100%.

The interval for the precision, k = 5, n = 11 (p = 0.4545):

```
z²/n   = 3.8415 / 11                     = 0.3492
den    = 1 + 0.3492                      = 1.3492
center = (0.4545 + 0.3492/2) / 1.3492
       = 0.6292 / 1.3492                 = 0.4663
inner  = 0.4545 * 0.5455 / 11 + 3.8415 / (4 * 121)
       = 0.02254 + 0.00794               = 0.03048
half   = (1.96 / 1.3492) * sqrt(0.03048)
       = 1.4527 * 0.1746                 = 0.2536
low    = 0.4663 - 0.2536                 = 0.2127
high   = 0.4663 + 0.2536                 = 0.7199
```

**21.3% to 72.0%**, the interval the README prints. For the recall,
k = 5, n = 5: den = 1 + 0.7683 = 1.7683, center = 1.3841 / 1.7683 =
0.7828, half = (1.96 / 1.7683) * sqrt(0.0384) = 0.2172, so the interval is
**56.6% to 100%**, also as printed. Five real breaks are not enough to
rule out a recall of 60%; the README says the same.

## What this example does not show

- The fixture has one change of each kind and no noise. On real modules
  most incompatible changes are never used by a given project; on the 88
  upgrades a raw diff warned on 43, `impact` on 11 (README).
- Every hit here is a real break. On real code, per line, 1 of 80
  reported lines broke; most of the others name one protobuf constant
  (`protoimpl.MaxVersion`) in generated files, which changed value but
  still compiled.
- A type-level diff cannot see behaviour changes behind the same
  signature, and the usage pass loads only non-test code on one platform.
  The full list is HOW_IT_WORKS.md section 9.
