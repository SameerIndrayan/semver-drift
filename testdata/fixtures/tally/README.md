# Fixture module: example.com/tally

Three hand-written releases of a tiny module, used to check the `history`
command's timeline against one worked out by hand. Synthetic, written for
this repo.

| Pair | Step | What changed | Expected verdict |
|---|---|---|---|
| v1.0.0 -> v1.0.1 | patch | `Add` subtracted instead of adding; fixed inside the function body, plus a new unexported `clamp` helper | compatible, no exported change |
| v1.0.1 -> v1.1.0 | minor | `(*Counter).Add` parameter `int` -> `int64`; `(*Counter).Reset` added; `Sum` added; the unexported field `n` became `int64` | breaking: 1 incompatible (the `Add` signature, a semver violation because the step is minor), 2 compatible (the two additions) |

Why each line:

- A body change and a new unexported function are invisible to other
  modules, so the patch release keeps its promise.
- `c.Add(n)` with an `int` variable `n` stops compiling once `Add` takes an
  `int64`, so the minor release breaks its promise.
- `Reset` and `Sum` are new names; no existing caller can be affected.
- `n` starts with a lower-case letter, so no other package can see it.

Expected timeline: 3 releases, 2 pairs; 1 compatible, 1 breaking, 0
unknown; 1 semver violation; per step: patch 1 pair (0 breaking), minor 1
pair (1 breaking).
