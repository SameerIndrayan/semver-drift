const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const L = require("../src/logic.js");

const fixture = (name) => JSON.parse(fs.readFileSync(path.join(__dirname, "fixtures", name), "utf8"));

// Minimal stand-in for fetch: maps URLs to {status, body} or throws.
function fakeFetch(routes) {
  const calls = [];
  const impl = async (url) => {
    calls.push(url);
    const r = routes[url];
    if (r instanceof Error) throw r;
    if (!r) return { status: 404, ok: false, json: async () => fixture("error-not-in-sample.json") };
    return { status: r.status, ok: r.status >= 200 && r.status < 300, json: async () => r.body };
  };
  impl.calls = calls;
  return impl;
}

test("candidateModules lists package-path prefixes, longest first", () => {
  assert.deepEqual(L.candidateModules("https://pkg.go.dev/github.com/stretchr/testify/assert@v1.10.0#Equal"), [
    "github.com/stretchr/testify/assert",
    "github.com/stretchr/testify",
    "github.com/stretchr",
    "github.com",
  ]);
  assert.deepEqual(L.candidateModules("https://pkg.go.dev/gopkg.in/yaml.v3"), ["gopkg.in/yaml.v3", "gopkg.in"]);
});

test("candidateModules ignores standard library, site pages and other hosts", () => {
  assert.deepEqual(L.candidateModules("https://pkg.go.dev/net/http"), []);
  assert.deepEqual(L.candidateModules("https://pkg.go.dev/search?q=yaml"), []);
  assert.deepEqual(L.candidateModules("https://example.com/github.com/a/b"), []);
  assert.deepEqual(L.candidateModules("not a url"), []);
});

test("diffURL encodes the query", () => {
  assert.equal(
    L.diffURL("github.com/stretchr/testify", "v1.9.0", "v1.10.0"),
    "http://127.0.0.1:7070/api/v1/diff?module=github.com%2Fstretchr%2Ftestify&from=v1.9.0&to=v1.10.0",
  );
});

test("lookupHistory skips 404 prefixes and returns the first module found", async () => {
  const hist = fixture("history-testify.json");
  const f = fakeFetch({ [L.historyURL("github.com/stretchr/testify")]: { status: 200, body: hist } });
  const res = await L.lookupHistory(L.candidateModules("https://pkg.go.dev/github.com/stretchr/testify/assert"), f);
  assert.equal(res.state, "ok");
  assert.equal(res.module, "github.com/stretchr/testify");
  assert.equal(f.calls.length, 2); // .../assert (404), then the module
});

test("lookupHistory reports a module that is not in the sample", async () => {
  const res = await L.lookupHistory(["example.com/none"], fakeFetch({}));
  assert.deepEqual(res, { state: "not-in-sample" });
});

test("lookupHistory reports a server that is not running", async () => {
  const down = new TypeError("Failed to fetch");
  const f = fakeFetch({ [L.historyURL("github.com/a/b")]: down });
  const res = await L.lookupHistory(["github.com/a/b"], f);
  assert.equal(res.state, "server-down");
  assert.match(res.error, /Failed to fetch/);
});

test("lookupHistory surfaces API errors other than 404", async () => {
  const body = { error: { code: "origin_not_allowed", message: "origin x is not allowed" } };
  const f = fakeFetch({ [L.historyURL("github.com/a/b")]: { status: 403, body } });
  assert.deepEqual(await L.lookupHistory(["github.com/a/b"], f), { state: "error", error: "origin x is not allowed" });
});

// Expected values read off the saved real response by hand: 31 releases,
// pairs v1.8.4..v1.12.1 analysed, three minor steps breaking.
test("timelineModel and summarize on the saved testify history", () => {
  const model = L.timelineModel(fixture("history-testify.json"));
  assert.equal(model.length, 31);
  assert.equal(model[0].status, "first");
  const byVersion = Object.fromEntries(model.map((p) => [p.version, p]));
  assert.deepEqual(
    { status: byVersion["v1.10.0"].status, from: byVersion["v1.10.0"].from, step: byVersion["v1.10.0"].step, breaking: byVersion["v1.10.0"].breaking, violation: byVersion["v1.10.0"].violation },
    { status: "breaking", from: "v1.9.0", step: "minor", breaking: 1, violation: true },
  );
  assert.equal(byVersion["v1.12.0"].breaking, 8);
  assert.equal(byVersion["v1.9.0"].status, "compatible");
  assert.equal(byVersion["v1.8.4"].status, "not_analysed");
  assert.deepEqual(L.summarize(model), {
    releases: 31, compatible: 3, breaking: 3, unknown: 0, notAnalysed: 24, violations: 3,
  });
});

test("timelineSVG draws one circle per release with status colours", () => {
  const model = L.timelineModel(fixture("history-testify.json"));
  const svg = L.timelineSVG(model, 600);
  assert.equal((svg.match(/<circle /g) || []).length, 31);
  assert.equal((svg.match(/data-status="breaking"/g) || []).length, 3);
  // first circle at the left padding, last at width - padding
  assert.match(svg, /<circle cx="12\.0"/);
  assert.match(svg, /<circle cx="588\.0"[^>]*data-version="v1\.12\.1"/);
});

test("timelineSVG escapes text", () => {
  const svg = L.timelineSVG([{ version: "v1<script>", status: "unknown", step: "", breaking: 0, violation: false }]);
  assert.ok(!svg.includes("<script>"));
  assert.ok(svg.includes("v1&lt;script&gt;"));
});

test("saved diff response has the expected incompatible change", () => {
  const d = fixture("diff-testify-v1.9.0-v1.10.0.json");
  const breaking = d.changes.filter((c) => c.breaking);
  assert.equal(d.status, "breaking");
  assert.equal(breaking.length, 1);
  assert.equal(breaking[0].symbol, "FunctionalOptionsArgument");
  assert.equal(breaking[0].message, "old is comparable, new is not");
});
