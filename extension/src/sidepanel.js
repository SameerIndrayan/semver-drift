// side panel page: reads the active tab url, asks the local server, draws with logic.js
(function () {
  "use strict";
  const L = globalThis.SemverDrift;
  const $ = (id) => document.getElementById(id);
  let shownURL = null; // url the panel was last drawn for
  let ticket = 0; // bumped on every load so a late answer for an old tab is dropped
  let view = null;

  function el(tag, text, cls) {
    const e = document.createElement(tag);
    if (text !== undefined) e.textContent = text; // text only, never html from the server
    if (cls) e.className = cls;
    return e;
  }

  function reset(status) {
    $("module").textContent = "";
    $("status").textContent = status;
    $("timeline").replaceChildren();
    $("legend").hidden = true;
    $("pick-label").hidden = true;
    $("pick").replaceChildren();
    $("detail").replaceChildren();
  }

  async function load(url) {
    if (url === shownURL) return;
    shownURL = url;
    const mine = ++ticket;
    const candidates = url ? L.candidateModules(url) : [];
    if (candidates.length === 0) {
      view = null;
      reset("Open a module page on pkg.go.dev.");
      return;
    }
    reset("Loading release history...");
    const res = await L.lookupHistory(candidates, fetch);
    if (mine !== ticket) return; // the tab changed meanwhile
    view = L.panelView(res, L.pageVersion(url));
    if (view.kind !== "timeline" && view.kind !== "not-analysed") {
      reset(view.message);
      return;
    }
    drawHistory();
    if (view.selected) select(view.selected);
  }

  function drawHistory() {
    const s = view.summary;
    $("module").textContent = view.module + (view.license ? ` (${view.license})` : "");
    $("status").textContent = view.kind === "not-analysed" ? view.message :
      `${s.releases} releases: ${s.breaking} breaking, ${s.compatible} compatible, ${s.unknown} unknown, ` +
      `${s.notAnalysed} not analysed; ${s.violations} break a semver promise.`;
    $("legend").hidden = false;
    const pick = $("pick");
    pick.replaceChildren(el("option", "pick a release", ""));
    for (const pt of L.selectable(view.model).slice().reverse()) {
      const o = el("option", `${pt.version} (${pt.status.replace("_", " ")}${pt.breaking ? ", " + pt.breaking + " incompatible" : ""})`);
      o.value = pt.version;
      pick.appendChild(o);
    }
    $("pick-label").hidden = false;
    drawTimeline();
  }

  function drawTimeline() {
    const width = Math.max(200, document.body.clientWidth - 4);
    $("timeline").innerHTML = L.timelineSVG(view.model, width, view.selected || ""); // timelineSVG escapes every value
  }

  async function select(version) {
    const pt = view.model.find((p) => p.version === version);
    if (!pt || !pt.from) return;
    view.selected = version;
    $("pick").value = version;
    drawTimeline();
    const detail = $("detail");
    const note = pt.status === "not_analysed" ? " (not analysed yet, the server downloads and compares both releases now)" : "";
    detail.replaceChildren(el("p", `Comparing ${pt.from} -> ${pt.version}...${note}`));
    const mine = ticket;
    const d = await L.lookupDiff(view.module, pt.from, pt.version, fetch);
    if (mine !== ticket || view.selected !== version) return; // user moved on
    if (d.state !== "ok") {
      detail.replaceChildren(el("p", d.state === "server-down" ? "The local server stopped answering." : "Could not load the diff: " + d.error));
      return;
    }
    drawDiff(L.diffView(d.report));
  }

  function drawDiff(dv) {
    const detail = $("detail");
    const t = dv.totals;
    detail.replaceChildren(
      el("h2", `${dv.title}: ${dv.status} (${dv.step} step)`),
      el("p", `${t.removed} removed, ${t.changed} changed (${t.incompatible} incompatible), ${t.added} added.`),
    );
    if (dv.errors.length) detail.appendChild(el("p", dv.errors.join("\n"), "errors"));
    for (const g of dv.groups) {
      detail.appendChild(el("h3", g.rel));
      const ul = el("ul");
      for (const [label, items] of [["removed", g.removed], ["changed", g.changed]]) {
        for (const c of items) {
          const li = el("li", c.symbol + " ", c.breaking ? "" : "compat");
          li.appendChild(el("span", `${label}: ${c.message}`, "tag"));
          ul.appendChild(li);
        }
      }
      if (g.added) ul.appendChild(el("li", `+${g.added} added`, "compat"));
      detail.appendChild(ul);
    }
  }

  $("timeline").addEventListener("click", (ev) => {
    const v = ev.target.getAttribute && ev.target.getAttribute("data-version");
    if (v && view) select(v);
  });
  window.addEventListener("resize", () => {
    if (view && view.model) drawTimeline(); // the panel can be dragged wider
  });
  $("pick").addEventListener("change", (ev) => {
    if (ev.target.value && view) select(ev.target.value);
  });

  async function fromActiveTab() {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
    load(tab && tab.url ? tab.url : ""); // url is only visible for pkg.go.dev tabs, the host permission
  }
  chrome.tabs.onActivated.addListener(fromActiveTab);
  chrome.tabs.onUpdated.addListener((_id, change, tab) => {
    if (tab.active && change.url) load(change.url);
  });
  fromActiveTab();
})();
