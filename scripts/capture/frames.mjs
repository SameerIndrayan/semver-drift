// turns a recorded terminal session into gif frames, pure so node:test can check it

export function escapeHTML(s) {
  return String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;"); // output goes into a pre, quotes are fine
}

// steps are {cmd, output} as run, output is shown exactly, only a trailing newline is dropped
export function planFrames(steps, opt = {}) {
  const chunk = opt.chunk ?? 3; // characters typed per frame
  const typeMs = opt.typeMs ?? 50;
  const pauseMs = opt.pauseMs ?? 500; // after the command is typed, like pressing enter
  const readMs = opt.readMs ?? 2200; // time to read an output
  const endMs = opt.endMs ?? 5000; // the last frame stays up before the gif loops
  const frames = [];
  const done = []; // lines already on screen
  for (const [i, s] of steps.entries()) {
    for (let n = chunk; n < s.cmd.length; n += chunk) {
      frames.push({ lines: [...done, { kind: "cmd", text: s.cmd.slice(0, n) }], cursor: true, ms: typeMs });
    }
    frames.push({ lines: [...done, { kind: "cmd", text: s.cmd }], cursor: true, ms: pauseMs });
    done.push({ kind: "cmd", text: s.cmd });
    const out = s.output.replace(/\n$/, "");
    if (out !== "") for (const line of out.split("\n")) done.push({ kind: "out", text: line });
    frames.push({ lines: [...done], cursor: false, ms: i === steps.length - 1 ? endMs : readMs });
  }
  return frames;
}

export function terminalHTML(frame, opt = {}) {
  const prompt = opt.prompt ?? "$ ";
  const rows = opt.rows ?? frame.lines.length + 1; // fixed size so every frame has the same height
  const body = frame.lines.map((l, i) => {
    const last = i === frame.lines.length - 1;
    const cur = last && frame.cursor ? '<span class="cur"> </span>' : "";
    if (l.kind === "cmd") return `<span class="p">${escapeHTML(prompt)}</span><b>${escapeHTML(l.text)}</b>${cur}`;
    return escapeHTML(l.text) + cur;
  });
  while (body.length < rows) body.push("");
  return '<!doctype html><meta charset="utf-8"><style>' +
    "html,body{margin:0;background:#1e1e1e}pre{color:#d4d4d4;font:13px/19px Menlo,monospace;padding:14px 16px;margin:0;white-space:pre}" +
    "b{color:#e8e8e8;font-weight:normal}.p{color:#8fd18f}.cur{background:#d4d4d4}" +
    `</style><pre>${body.join("\n")}</pre>`;
}

// most lines over the whole session, the height every frame is drawn at
export function maxRows(frames) {
  return Math.max(1, ...frames.map((f) => f.lines.length));
}

// widest line in characters, prompt included, so the gif is wide enough to never wrap
export function maxCols(frames, prompt = "$ ") {
  let w = 1;
  for (const f of frames) for (const l of f.lines) w = Math.max(w, l.text.length + (l.kind === "cmd" ? prompt.length + 1 : 0)); // +1 for the cursor
  return w;
}

// ffmpeg concat list, the last file is repeated because concat ignores the last duration
export function concatList(files, frames) {
  const out = [];
  files.forEach((f, i) => out.push(`file '${f}'`, `duration ${(frames[i].ms / 1000).toFixed(3)}`));
  if (files.length) out.push(`file '${files[files.length - 1]}'`);
  return out.join("\n") + "\n";
}
