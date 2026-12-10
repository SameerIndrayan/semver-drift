// Pure functions shared by the side panel and the node:test suite. No DOM
// and no chrome.* APIs in this file.
(function (root) {
  "use strict";

  const API_BASE = "http://127.0.0.1:7070/api/v1";

  // pkg.go.dev shows packages, not modules: /github.com/spf13/cobra/doc@v1.8.0
  // is package "doc" of module github.com/spf13/cobra. The module is some
  // prefix of the package path, so return every prefix, longest first, and
  // let the caller try them in order.
  function candidateModules(pageURL) {
    let url;
    try {
      url = new URL(pageURL);
    } catch {
      return [];
    }
    if (url.hostname !== "pkg.go.dev") return [];
    let path = decodeURIComponent(url.pathname).replace(/^\/+|\/+$/g, "");
    path = path.replace(/@[^/]*/, ""); // drop "@version"
    const parts = path.split("/").filter(Boolean);
    // Module paths need a dot in the first element (a host name); this skips
    // standard-library pages like /net/http and site pages like /search.
    if (parts.length === 0 || !parts[0].includes(".")) return [];
    const out = [];
    for (let n = parts.length; n >= 1; n--) out.push(parts.slice(0, n).join("/"));
    return out;
  }

  function historyURL(module) {
    return `${API_BASE}/history?module=${encodeURIComponent(module)}`;
  }

  function diffURL(module, from, to) {
    const q = new URLSearchParams({ module, from, to });
    return `${API_BASE}/diff?${q}`;
  }

  // Try each candidate module against the API. Returns one of
  //   {state: "ok", module, history}
  //   {state: "not-in-sample"}   no candidate is in the analysed sample
  //   {state: "server-down", error}
  //   {state: "error", error}
  async function lookupHistory(candidates, fetchImpl) {
    for (const module of candidates) {
      let resp;
      try {
        resp = await fetchImpl(historyURL(module));
      } catch (err) {
        return { state: "server-down", error: String(err && err.message ? err.message : err) };
      }
      if (resp.status === 404) continue;
      let body;
      try {
        body = await resp.json();
      } catch {
        return { state: "error", error: `bad JSON from server (HTTP ${resp.status})` };
      }
      if (!resp.ok) {
        const msg = body && body.error ? body.error.message : `HTTP ${resp.status}`;
        return { state: "error", error: msg };
      }
      return { state: "ok", module, history: body };
    }
    return { state: "not-in-sample" };
  }

  // One point per release. A release's status is the verdict of the pair
  // that ends at it (the first release has none).
  function timelineModel(history) {
    const byNew = new Map();
    for (const p of history.pairs || []) byNew.set(p.new, p);
    return (history.releases || []).map((r, i) => {
      const p = byNew.get(r.version);
      const status = p ? p.status : "first";
      return {
        index: i,
        version: r.version,
        published: r.published || "",
        from: p ? p.old : "",
        step: p ? p.step : "",
        status,
        breaking: p ? p.breaking : 0,
        violation: p ? p.violation : false,
      };
    });
  }

  function summarize(model) {
    const s = { releases: model.length, compatible: 0, breaking: 0, unknown: 0, notAnalysed: 0, violations: 0 };
    for (const pt of model) {
      if (pt.status === "compatible") s.compatible++;
      else if (pt.status === "breaking") s.breaking++;
      else if (pt.status === "unknown") s.unknown++;
      else if (pt.status === "not_analysed") s.notAnalysed++;
      if (pt.violation) s.violations++;
    }
    return s;
  }

  const COLORS = {
    compatible: "#2e7d32",
    breaking: "#c62828",
    unknown: "#9e9e9e",
    not_analysed: "#ffffff",
    first: "#ffffff",
  };

  function escapeXML(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  }

  // SVG string with one circle per release, evenly spaced. Breaking
  // releases that violate semver get a thicker ring.
  function timelineSVG(model, width = 600, selected = "") {
    const h = 44, pad = 12, y = 20, r = 6;
    const n = model.length;
    const step = n > 1 ? (width - 2 * pad) / (n - 1) : 0;
    const parts = [`<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${h}" role="img" aria-label="release timeline">`];
    parts.push(`<line x1="${pad}" y1="${y}" x2="${width - pad}" y2="${y}" stroke="#bbb" stroke-width="1"/>`);
    model.forEach((pt, i) => {
      const x = n > 1 ? pad + i * step : width / 2;
      const fill = COLORS[pt.status] || COLORS.unknown;
      const stroke = pt.violation ? "#000" : "#666";
      const sw = pt.violation ? 2.5 : 1;
      if (pt.version === selected) parts.push(`<circle cx="${x.toFixed(1)}" cy="${y}" r="${r + 4}" fill="none" stroke="#1565c0" stroke-width="2" class="sd-selected"/>`); // ring behind the picked release
      const title = `${pt.version}: ${pt.status.replace("_", " ")}` + (pt.step ? ` (${pt.step} step)` : "") +
        (pt.breaking ? `, ${pt.breaking} incompatible` : "");
      parts.push(
        `<circle cx="${x.toFixed(1)}" cy="${y}" r="${r}" fill="${fill}" stroke="${stroke}" stroke-width="${sw}" data-version="${escapeXML(pt.version)}" data-status="${pt.status}"><title>${escapeXML(title)}</title></circle>`,
      );
    });
    parts.push("</svg>");
    return parts.join("");
  }

  // the version in the page url, /go.uber.org/zap@v1.15.0/zapcore gives v1.15.0
  function pageVersion(pageURL) {
    let url;
    try {
      url = new URL(pageURL);
    } catch {
      return "";
    }
    if (url.hostname !== "pkg.go.dev") return "";
    const m = decodeURIComponent(url.pathname).match(/@([^/]+)/);
    return m ? m[1] : ""; // "" when the page shows the latest
  }

  // fetch one pair, same states as lookupHistory
  async function lookupDiff(module, from, to, fetchImpl) {
    let resp;
    try {
      resp = await fetchImpl(diffURL(module, from, to));
    } catch (err) {
      return { state: "server-down", error: String(err && err.message ? err.message : err) };
    }
    let body;
    try {
      body = await resp.json();
    } catch {
      return { state: "error", error: `bad JSON from server (HTTP ${resp.status})` };
    }
    if (!resp.ok) {
      return { state: "error", error: body && body.error ? body.error.message : `HTTP ${resp.status}` };
    }
    return { state: "ok", report: body };
  }

  // a release can be picked only if a pair ends at it, the first one has nothing to compare with
  function selectable(model) {
    return model.filter((pt) => pt.from !== "");
  }

  // pick what the panel shows: the asked version if it has a pair, else the newest breaking release,
  // else the newest analysed one, else null (nothing analysed yet)
  function selectRelease(model, wanted) {
    const pts = selectable(model);
    const asked = wanted ? pts.find((pt) => pt.version === wanted) : undefined;
    if (asked) return asked.version; // a not analysed pair is fine here, the server analyses it on request
    for (let i = pts.length - 1; i >= 0; i--) if (pts[i].status === "breaking") return pts[i].version;
    for (let i = pts.length - 1; i >= 0; i--) if (pts[i].status !== "not_analysed") return pts[i].version;
    return null;
  }

  // what the panel says for a history lookup, before any diff is loaded
  function panelView(res, wanted) {
    if (!res || res.state === "server-down") {
      return { kind: "server-down", message: "the local server is not running at 127.0.0.1:7070, start it with: semver-drift serve" };
    }
    if (res.state === "not-in-sample") {
      return { kind: "not-in-sample", message: "this module is not in the analysed sample" };
    }
    if (res.state !== "ok") return { kind: "error", message: "server error: " + res.error };
    const model = timelineModel(res.history);
    const summary = summarize(model);
    const selected = selectRelease(model, wanted);
    const analysed = summary.compatible + summary.breaking + summary.unknown;
    const view = { kind: "timeline", module: res.module, license: res.history.license || "", model, summary, selected, message: "" };
    if (analysed === 0) {
      view.kind = "not-analysed"; // in the sample but no pair done yet, the timeline still shows the releases
      view.message = `none of the ${selectable(model).length} release pairs is analysed yet, run: semver-drift history ${res.module} (or pick a release to analyse that one pair)`;
    }
    return view;
  }

  const REMOVED = new Set(["removed"]);
  const CHANGED = new Set(["signature-changed", "type-changed", "other"]);

  // removed and changed symbols of one diff report grouped by package, packages and symbols sorted,
  // added ones only counted
  function groupChanges(report) {
    const mod = report.module || "";
    const byPkg = new Map();
    for (const c of report.changes || []) {
      let g = byPkg.get(c.package);
      if (!g) {
        const rel = c.package === mod ? "." : c.package.startsWith(mod + "/") ? c.package.slice(mod.length + 1) : c.package;
        g = { package: c.package, rel, removed: [], changed: [], added: 0 };
        byPkg.set(c.package, g);
      }
      const item = { symbol: c.symbol || "(whole package)", kind: c.kind, breaking: c.breaking, message: c.message };
      if (REMOVED.has(c.kind)) g.removed.push(item);
      else if (CHANGED.has(c.kind)) g.changed.push(item);
      else g.added++; // kind added
    }
    const bySymbol = (a, b) => (a.symbol < b.symbol ? -1 : a.symbol > b.symbol ? 1 : 0);
    const groups = [...byPkg.values()].sort((a, b) => (a.package < b.package ? -1 : a.package > b.package ? 1 : 0));
    for (const g of groups) {
      g.removed.sort(bySymbol);
      g.changed.sort(bySymbol);
    }
    return groups;
  }

  // the detail block for the selected release: header, groups with something removed or changed,
  // totals and the errors of an unknown pair
  function diffView(report) {
    const all = groupChanges(report);
    const totals = { removed: 0, changed: 0, incompatible: 0, added: 0 };
    for (const g of all) {
      totals.removed += g.removed.length;
      totals.changed += g.changed.length;
      totals.added += g.added;
      totals.incompatible += g.removed.concat(g.changed).filter((c) => c.breaking).length;
    }
    return {
      title: `${report.old} -> ${report.new}`,
      step: report.step,
      status: report.status,
      groups: all.filter((g) => g.removed.length + g.changed.length > 0), // packages with only additions stay out of the list
      totals,
      errors: report.errors || [],
    };
  }

  const api = {
    API_BASE, candidateModules, pageVersion, historyURL, diffURL, lookupHistory, lookupDiff, timelineModel, summarize,
    selectable, selectRelease, panelView, groupChanges, diffView, timelineSVG, escapeXML,
  };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.SemverDrift = api;
})(globalThis);
