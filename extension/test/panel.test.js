const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const L = require("../src/logic.js");

const fixture = (name) => JSON.parse(fs.readFileSync(path.join(__dirname, "fixtures", name), "utf8"));

// fixtures saved from semver-drift serve -cache .cache on 2026-12-10, values below counted by hand from the files
const zap = () => fixture("history-zap.json"); // 36 releases, 17 pairs analysed, 2 breaking (v1.15.0 and v1.16.0)
const runc = () => fixture("history-runc.json"); // 59 releases in the sample, no pair analysed

// fetch stand-in, url -> {status, body}, an Error is thrown like a refused connection
function fakeFetch(routes) {
  return async (url) => {
    const r = routes[url];
    if (r instanceof Error) throw r;
    if (!r) return { status: 404, ok: false, json: async () => fixture("error-not-in-sample.json") };
    return { status: r.status, ok: r.status >= 200 && r.status < 300, json: async () => r.body };
  };
}
const refused = () => new TypeError("fetch failed"); // what node 24 fetch throws for a closed port, checked on 127.0.0.1:7079

test("pageVersion reads the version from the page url", () => {
  assert.equal(L.pageVersion("https://pkg.go.dev/go.uber.org/zap@v1.15.0/zapcore#Field"), "v1.15.0");
  assert.equal(L.pageVersion("https://pkg.go.dev/go.uber.org/zap"), "");
  assert.equal(L.pageVersion("https://example.com/go.uber.org/zap@v1.15.0"), "");
  assert.equal(L.pageVersion("nope"), "");
});

test("selectRelease prefers the page version, then the newest breaking release", () => {
  const model = L.timelineModel(zap());
  assert.equal(L.selectable(model).length, 35); // every release but the first
  assert.equal(L.selectRelease(model, "v1.15.0"), "v1.15.0");
  assert.equal(L.selectRelease(model, ""), "v1.16.0"); // newest breaking, newer releases are all compatible
  assert.equal(L.selectRelease(model, "v1.14.0"), "v1.14.0"); // not analysed but asked for, the server analyses it on request
  assert.equal(L.selectRelease(model, "v1.0.0"), "v1.16.0"); // first release has no pair
  assert.equal(L.selectRelease(model, "v9.9.9"), "v1.16.0"); // not a release of zap
});

test("selectRelease falls back to the newest analysed release when none breaks", () => {
  const h = zap();
  for (const p of h.pairs) if (p.status === "breaking") p.status = "compatible"; // same history with the two breaks turned off
  assert.equal(L.selectRelease(L.timelineModel(h), ""), "v1.28.0");
});

test("panelView on zap: timeline with counts and the default selection", () => {
  const v = L.panelView({ state: "ok", module: "go.uber.org/zap", history: zap() }, "");
  assert.equal(v.kind, "timeline");
  assert.equal(v.license, "MIT");
  assert.equal(v.selected, "v1.16.0");
  assert.deepEqual(v.summary, { releases: 36, compatible: 15, breaking: 2, unknown: 0, notAnalysed: 18, violations: 2 });
});

test("panelView on a sampled module with no pair analysed (runc)", () => {
  const v = L.panelView({ state: "ok", module: "github.com/opencontainers/runc", history: runc() }, "");
  assert.equal(v.kind, "not-analysed");
  assert.equal(v.selected, null);
  assert.equal(v.summary.releases, 59);
  assert.equal(v.summary.notAnalysed, 58);
  assert.match(v.message, /none of the 58 release pairs is analysed yet/);
  assert.match(v.message, /semver-drift history github\.com\/opencontainers\/runc/);
  // the page version still picks a release, that one pair gets analysed when the diff is asked for
  assert.equal(L.panelView({ state: "ok", module: "github.com/opencontainers/runc", history: runc() }, "v1.6.0").selected, "v1.6.0");
});

test("panelView end to end: server down, module not in the sample, api error", async () => {
  const url = "https://pkg.go.dev/go.uber.org/zap@v1.15.0/zapcore";
  const cands = L.candidateModules(url);
  const down = await L.lookupHistory(cands, fakeFetch({ [L.historyURL(cands[0])]: refused() }));
  assert.equal(L.panelView(down, "").kind, "server-down");
  assert.match(L.panelView(down, "").message, /semver-drift serve/);
  assert.equal(L.panelView(undefined, "").kind, "server-down"); // no answer at all

  const none = await L.lookupHistory(L.candidateModules("https://pkg.go.dev/example.com/none"), fakeFetch({}));
  assert.deepEqual(L.panelView(none, ""), { kind: "not-in-sample", message: "this module is not in the analysed sample" });

  const body = { error: { code: "origin_not_allowed", message: "origin x is not allowed" } };
  const bad = await L.lookupHistory(cands, fakeFetch({ [L.historyURL(cands[0])]: { status: 403, body } }));
  assert.deepEqual(L.panelView(bad, ""), { kind: "error", message: "server error: origin x is not allowed" });

  const ok = await L.lookupHistory(cands, fakeFetch({ [L.historyURL("go.uber.org/zap")]: { status: 200, body: zap() } }));
  const v = L.panelView(ok, L.pageVersion(url));
  assert.equal(v.module, "go.uber.org/zap"); // .../zapcore got 404 first
  assert.equal(v.selected, "v1.15.0");
});

test("lookupDiff states: ok, server down, error body", async () => {
  const rep = fixture("diff-zap-v1.14.1-v1.15.0.json");
  const u = L.diffURL("go.uber.org/zap", "v1.14.1", "v1.15.0");
  assert.deepEqual(await L.lookupDiff("go.uber.org/zap", "v1.14.1", "v1.15.0", fakeFetch({ [u]: { status: 200, body: rep } })), { state: "ok", report: rep });
  const down = await L.lookupDiff("go.uber.org/zap", "v1.14.1", "v1.15.0", fakeFetch({ [u]: refused() }));
  assert.deepEqual(down, { state: "server-down", error: "fetch failed" });
  const missing = await L.lookupDiff("example.com/none", "v1.0.0", "v1.1.0", fakeFetch({}));
  assert.deepEqual(missing, { state: "error", error: "module example.com/none is not in the analysed sample" });
  const notJSON = async () => ({ status: 502, ok: false, json: async () => { throw new SyntaxError("x"); } });
  assert.deepEqual(await L.lookupDiff("a.b/c", "v1.0.0", "v1.0.1", notJSON), { state: "error", error: "bad JSON from server (HTTP 502)" });
});

test("groupChanges on zap v1.14.1 -> v1.15.0 groups by package, sorted", () => {
  const groups = L.groupChanges(fixture("diff-zap-v1.14.1-v1.15.0.json"));
  assert.deepEqual(groups.map((g) => [g.rel, g.removed.length, g.changed.length, g.added]), [
    [".", 0, 1, 2], // SamplingConfig changed, SamplingConfig.Hook and WithCaller added
    ["zapcore", 0, 10, 7], // ten FieldType constants moved by one, seven new names
  ]);
  assert.deepEqual(groups[0].changed, [
    { symbol: "SamplingConfig", kind: "other", breaking: true, message: "old is comparable, new is not" },
  ]);
  assert.deepEqual(groups[1].changed.map((c) => c.symbol), [
    "ErrorType", "NamespaceType", "ReflectType", "SkipType", "StringerType",
    "Uint16Type", "Uint32Type", "Uint64Type", "Uint8Type", "UintptrType", // plain string order, so Uint8 after Uint64
  ]);
  assert.equal(groups[1].changed[0].message, "value changed from 25 to 26");
});

test("diffView on zap v1.14.1 -> v1.15.0 matches the pair in the history", () => {
  const dv = L.diffView(fixture("diff-zap-v1.14.1-v1.15.0.json"));
  assert.equal(dv.title, "v1.14.1 -> v1.15.0");
  assert.equal(dv.status, "breaking");
  assert.equal(dv.step, "minor");
  assert.deepEqual(dv.totals, { removed: 0, changed: 11, incompatible: 11, added: 9 }); // counts {added: 9, other: 11} in the file
  const pair = zap().pairs.find((p) => p.new === "v1.15.0");
  assert.equal(dv.totals.incompatible, pair.breaking); // the history said 11 too
  assert.deepEqual(dv.errors, []);
});

test("diffView on testify v1.9.0 -> v1.10.0 hides packages that only gained symbols", () => {
  const all = L.groupChanges(fixture("diff-testify-v1.9.0-v1.10.0.json"));
  assert.deepEqual(all.map((g) => [g.rel, g.changed.length, g.added]), [
    ["assert", 0, 9],
    ["assert/yaml", 0, 1],
    ["mock", 1, 1],
    ["require", 0, 8],
  ]);
  const yaml = all.find((g) => g.rel === "assert/yaml");
  assert.equal(yaml.added, 1); // the new package itself, symbol "" in the response
  const dv = L.diffView(fixture("diff-testify-v1.9.0-v1.10.0.json"));
  assert.deepEqual(dv.groups.map((g) => g.rel), ["mock"]);
  assert.equal(dv.groups[0].changed[0].symbol, "FunctionalOptionsArgument");
  assert.deepEqual(dv.totals, { removed: 0, changed: 1, incompatible: 1, added: 19 });
});

test("groupChanges names a removed package and keeps unknown errors", () => {
  // made up report in the response shape, no saved real pair removes a whole package or is unknown
  const dv = L.diffView({
    module: "example.com/m", old: "v1.0.0", new: "v1.1.0", step: "minor", status: "unknown",
    errors: ["example.com/m/b: does not type-check"],
    changes: [
      { package: "example.com/m/a", symbol: "", kind: "removed", breaking: true, message: "removed" },
      { package: "example.com/m", symbol: "F", kind: "signature-changed", breaking: true, message: "changed from func() to func(int)" },
      { package: "example.com/m", symbol: "Old", kind: "removed", breaking: true, message: "removed" },
    ],
  });
  assert.deepEqual(dv.groups.map((g) => [g.rel, g.removed.map((c) => c.symbol), g.changed.map((c) => c.symbol)]), [
    [".", ["Old"], ["F"]],
    ["a", ["(whole package)"], []],
  ]);
  assert.deepEqual(dv.errors, ["example.com/m/b: does not type-check"]);
});

test("timelineSVG rings the selected release only", () => {
  const model = L.timelineModel(zap());
  const svg = L.timelineSVG(model, 300, "v1.15.0");
  assert.equal((svg.match(/class="sd-selected"/g) || []).length, 1);
  assert.equal((svg.match(/data-version=/g) || []).length, 36);
  assert.ok(!L.timelineSVG(model, 300).includes("sd-selected"));
});
