// Content script: adds a panel to pkg.go.dev pages with the module's
// release timeline. All data comes from the background worker.
(function () {
  "use strict";
  const L = globalThis.SemverDrift;
  const candidates = L.candidateModules(location.href);
  if (candidates.length === 0) return;

  const panel = document.createElement("section");
  panel.className = "semver-drift-panel";
  panel.innerHTML = "<h2>semver-drift</h2><p class='sd-status'>Loading release history...</p>";
  const main = document.querySelector("main") || document.body;
  main.prepend(panel);
  const status = panel.querySelector(".sd-status");

  chrome.runtime.sendMessage({ type: "history", candidates }, (res) => {
    if (!res || res.state === "server-down") {
      status.textContent = "Local server not running. Start it with: semver-drift serve";
      return;
    }
    if (res.state === "not-in-sample") {
      status.textContent = "This module is not in the analysed sample.";
      return;
    }
    if (res.state !== "ok") {
      status.textContent = "Error: " + res.error;
      return;
    }
    const model = L.timelineModel(res.history);
    const s = L.summarize(model);
    status.textContent =
      `${res.module} (${res.history.license || "licence unknown"}): ${s.releases} releases, ` +
      `${s.breaking} breaking, ${s.compatible} compatible, ${s.unknown} unknown, ${s.notAnalysed} not analysed; ` +
      `${s.violations} break a semver promise.`;
    const wrap = document.createElement("div");
    wrap.innerHTML = L.timelineSVG(model, Math.min(900, main.clientWidth || 600));
    panel.appendChild(wrap);
    const detail = document.createElement("div");
    detail.className = "sd-detail";
    panel.appendChild(detail);
    wrap.addEventListener("click", (ev) => {
      const v = ev.target.getAttribute && ev.target.getAttribute("data-version");
      const pt = model.find((p) => p.version === v);
      if (!pt || !pt.from) return;
      detail.textContent = `Comparing ${pt.from} -> ${pt.version}...`;
      chrome.runtime.sendMessage({ type: "diff", module: res.module, from: pt.from, to: pt.version }, (d) => {
        if (!d || d.state !== "ok") {
          detail.textContent = "Could not load the diff.";
          return;
        }
        const rep = d.report;
        const lines = (rep.changes || []).filter((c) => c.breaking)
          .map((c) => `${c.package.replace(rep.module, "") || "."} ${c.symbol}: ${c.message}`);
        detail.textContent = `${rep.old} -> ${rep.new}: ${rep.status}` + (lines.length ? "\n" + lines.join("\n") : "");
      });
    });
  });
})();
