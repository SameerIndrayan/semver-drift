// Service worker: performs the requests to the local server. Requests from
// here carry the extension's origin (chrome-extension://<id>), which the
// server allows; the page's own origin is never used.
importScripts("logic.js");

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (msg && msg.type === "history") {
    SemverDrift.lookupHistory(msg.candidates, fetch).then(sendResponse);
    return true; // async response
  }
  if (msg && msg.type === "diff") {
    fetch(SemverDrift.diffURL(msg.module, msg.from, msg.to))
      .then((r) => r.json())
      .then((body) => sendResponse({ state: "ok", report: body }))
      .catch((err) => sendResponse({ state: "server-down", error: String(err) }));
    return true;
  }
  return false;
});
