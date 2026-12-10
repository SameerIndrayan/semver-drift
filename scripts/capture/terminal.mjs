// usage: node terminal.mjs <port> <session dir> <out dir> <prompt>, draws gif frames of a recorded session in headless chrome
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { connect } from "./cdp.mjs";
import { concatList, maxCols, maxRows, planFrames, terminalHTML } from "./frames.mjs";

const [port, sessionDir, outDir, prompt] = process.argv.slice(2);
const steps = []; // 1.cmd 1.out 2.cmd 2.out ... written by readme_images.sh as it ran them
for (let i = 1; existsSync(`${sessionDir}/${i}.cmd`); i++) {
  steps.push({ cmd: readFileSync(`${sessionDir}/${i}.cmd`, "utf8").trim(), output: readFileSync(`${sessionDir}/${i}.out`, "utf8") });
}
const frames = planFrames(steps);
const rows = maxRows(frames) + 1; // one spare row under the last line

const cdp = await connect(port);
const t = (await cdp.send("Target.createTarget", { url: "about:blank" })).targetId;
const s = await cdp.attach(t);
const height = rows * 19 + 28; // line height plus padding from terminalHTML
const width = Math.ceil(maxCols(frames, prompt) * 7.9) + 34; // menlo 13px is about 7.83px a character
await cdp.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false }, s);
const files = [];
for (const [i, f] of frames.entries()) {
  await cdp.evaluate(s, `document.open(); document.write(${JSON.stringify(terminalHTML(f, { prompt, rows }))}); document.close(); true`);
  const shot = await cdp.send("Page.captureScreenshot", { format: "png" }, s);
  const name = `frame${String(i).padStart(4, "0")}.png`;
  writeFileSync(`${outDir}/${name}`, Buffer.from(shot.data, "base64"));
  files.push(name);
}
writeFileSync(`${outDir}/frames.txt`, concatList(files, frames));
console.log(`${frames.length} frames, ${(frames.reduce((a, f) => a + f.ms, 0) / 1000).toFixed(1)} s, ${width}x${height}`);
cdp.close();
