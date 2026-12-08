// Pure functions shared by the content script, the background worker and
// the node:test suite. No DOM and no chrome.* APIs in this file.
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
  function timelineSVG(model, width = 600) {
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
      const title = `${pt.version}: ${pt.status.replace("_", " ")}` + (pt.step ? ` (${pt.step} step)` : "") +
        (pt.breaking ? `, ${pt.breaking} incompatible` : "");
      parts.push(
        `<circle cx="${x.toFixed(1)}" cy="${y}" r="${r}" fill="${fill}" stroke="${stroke}" stroke-width="${sw}" data-version="${escapeXML(pt.version)}" data-status="${pt.status}"><title>${escapeXML(title)}</title></circle>`,
      );
    });
    parts.push("</svg>");
    return parts.join("");
  }

  const api = { API_BASE, candidateModules, historyURL, diffURL, lookupHistory, timelineModel, summarize, timelineSVG, escapeXML };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.SemverDrift = api;
})(globalThis);
