// frame plan for the readme gif, every expected value worked out by hand
import { test } from "node:test";
import assert from "node:assert/strict";
import { concatList, escapeHTML, maxCols, maxRows, planFrames, terminalHTML } from "./frames.mjs";

test("a command is typed 3 characters a frame, then shown whole, then its output", () => {
  const f = planFrames([{ cmd: "go build", output: "ok\n" }]);
  assert.deepEqual(f.map((x) => x.lines.map((l) => l.text)), [["go "], ["go bui"], ["go build"], ["go build", "ok"]]); // 8 chars: 3, 6, then all
  assert.deepEqual(f.map((x) => x.ms), [50, 50, 500, 5000]); // last frame of the session holds longest
  assert.deepEqual(f.map((x) => x.cursor), [true, true, true, false]);
});

test("later commands are typed under the earlier output, empty output adds no line", () => {
  const f = planFrames([{ cmd: "ab", output: "" }, { cmd: "cdefg", output: "x\ny\n" }], { chunk: 2 });
  assert.deepEqual(f.map((x) => x.lines.map((l) => l.kind + ":" + l.text)), [
    ["cmd:ab"], // 2 chars with chunk 2: no partial frame
    ["cmd:ab"], // output frame, nothing printed
    ["cmd:ab", "cmd:cd"],
    ["cmd:ab", "cmd:cdef"],
    ["cmd:ab", "cmd:cdefg"],
    ["cmd:ab", "cmd:cdefg", "out:x", "out:y"],
  ]);
  assert.deepEqual(f.map((x) => x.ms), [500, 2200, 50, 50, 500, 5000]); // first output is read for 2.2 s, not the end hold
});

test("output keeps inner blank lines and spacing exactly", () => {
  const f = planFrames([{ cmd: "c", output: "a  b\n\n  c\n" }]);
  assert.deepEqual(f.at(-1).lines.map((l) => l.text), ["c", "a  b", "", "  c"]);
});

test("html escapes output so a go error with < or & stays text", () => {
  assert.equal(escapeHTML("a<b>&c"), "a&lt;b&gt;&amp;c");
  const h = terminalHTML({ lines: [{ kind: "out", text: "x <nil>" }], cursor: false }, { rows: 3 });
  assert.ok(h.includes("<pre>x &lt;nil&gt;\n\n</pre>")); // padded to 3 rows: 1 line and 2 empty
});

test("prompt is drawn on command lines and the cursor only on the last line", () => {
  const h = terminalHTML({ lines: [{ kind: "cmd", text: "a" }, { kind: "cmd", text: "b" }], cursor: true }, { prompt: "$ ", rows: 2 });
  assert.equal(h.split('class="cur"').length - 1, 1);
  assert.ok(h.includes('<span class="p">$ </span><b>b</b><span class="cur"> </span></pre>'));
});

test("size: most lines and widest line with prompt and cursor", () => {
  const f = planFrames([{ cmd: "abc", output: "0123456789\n" }]);
  assert.equal(maxRows(f), 2);
  assert.equal(maxCols(f, "$ "), 10); // output line of 10 beats 3 + 2 + 1
  assert.equal(maxCols([{ lines: [{ kind: "cmd", text: "0123456789" }] }], "dir $ "), 17); // 10 + 6 + 1
});

test("concat list gives each frame its duration and repeats the last file", () => {
  const txt = concatList(["a.png", "b.png"], [{ ms: 50 }, { ms: 5000 }]);
  assert.equal(txt, "file 'a.png'\nduration 0.050\nfile 'b.png'\nduration 5.000\nfile 'b.png'\n");
});
