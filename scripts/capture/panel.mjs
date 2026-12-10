// usage: node panel.mjs <port> <extension dir> <page url> <out dir>, real side panel next to a pkg.go.dev tab, both saved as png
import { writeFileSync } from "node:fs";
import { connect, sleep, waitFor } from "./cdp.mjs";

const [port, extDir, pageURL, outDir] = process.argv.slice(2);
const H = 640; // both shots get the same height so they line up
const cdp = await connect(port);

const ext = (await cdp.send("Extensions.loadUnpacked", { path: extDir })).id; // needs --enable-unsafe-extension-debugging
const page = (await cdp.send("Target.createTarget", { url: pageURL })).targetId;
const ps = await cdp.attach(page);
await cdp.send("Emulation.setDeviceMetricsOverride", { width: 1000, height: H, deviceScaleFactor: 1, mobile: false }, ps);
await waitFor("pkg.go.dev to load", () => cdp.evaluate(ps, `document.readyState === "complete"`), 30000);

// sidePanel.open only works inside a real user gesture, so a helper extension tab gets a dispatched mouse click
const helper = (await cdp.send("Target.createTarget", { url: `chrome-extension://${ext}/src/background.js` })).targetId;
const hs = await cdp.attach(helper);
await waitFor("helper tab", () => cdp.evaluate(hs, `typeof chrome.sidePanel === "object"`));
await cdp.evaluate(hs, `chrome.tabs.query({}).then((ts) => {
  const t = ts.find((x) => (x.url || "").startsWith("https://pkg.go.dev/")); // url is only visible for pkg.go.dev tabs
  addEventListener("mousedown", () => { chrome.sidePanel.open({ windowId: t.windowId }).then(() => { window.opened = true }) });
})`);
for (const type of ["mousePressed", "mouseReleased"]) {
  await cdp.send("Input.dispatchMouseEvent", { type, x: 20, y: 20, button: "left", clickCount: 1 }, hs);
}
await waitFor("side panel to open", () => cdp.evaluate(hs, "window.opened === true"));
const panel = await waitFor("side panel target", async () => (await cdp.targets()).find((t) => t.url === `chrome-extension://${ext}/src/sidepanel.html`));
await cdp.send("Target.closeTarget", { targetId: helper }); // pkg.go.dev becomes the active tab again, the panel follows it
await cdp.send("Target.activateTarget", { targetId: page });

const ss = await cdp.attach(panel.id);
await cdp.send("Emulation.setDeviceMetricsOverride", { width: 420, height: H, deviceScaleFactor: 1, mobile: false }, ss);
const shown = await waitFor("panel to show the diff", () => cdp.evaluate(ss, `(() => {
  const h2 = document.querySelector("#detail h2");
  return h2 && { module: document.getElementById("module").textContent, status: document.getElementById("status").textContent, picked: document.getElementById("pick").value, diff: h2.textContent, totals: h2.nextElementSibling.textContent };
})()`), 60000);
await sleep(300); // the timeline redraws on the resize

for (const [name, s] of [["page", ps], ["panel", ss]]) {
  const shot = await cdp.send("Page.captureScreenshot", { format: "png" }, s);
  writeFileSync(`${outDir}/${name}.png`, Buffer.from(shot.data, "base64"));
}
console.log(JSON.stringify(shown, null, 1)); // what the panel said, for the readme
cdp.close();
