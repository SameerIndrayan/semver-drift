// tiny chrome devtools protocol client over the websocket node 22+ ships, no npm deps

export async function connect(port) {
  const ver = await (await fetch(`http://127.0.0.1:${port}/json/version`)).json(); // browser level endpoint
  const ws = new WebSocket(ver.webSocketDebuggerUrl);
  await new Promise((ok, fail) => { ws.onopen = ok; ws.onerror = fail; });
  let next = 0;
  const waiting = new Map();
  ws.onmessage = (m) => {
    const d = JSON.parse(m.data);
    if (!d.id || !waiting.has(d.id)) return; // events are not used here
    const { ok, fail, method } = waiting.get(d.id);
    waiting.delete(d.id);
    if (d.error) fail(new Error(`${method}: ${d.error.message}`));
    else ok(d.result);
  };
  const send = (method, params = {}, sessionId) => new Promise((ok, fail) => {
    const id = ++next;
    waiting.set(id, { ok, fail, method });
    ws.send(JSON.stringify({ id, method, params, sessionId }));
  });
  const targets = async () => (await fetch(`http://127.0.0.1:${port}/json/list`)).json(); // also lists service workers and the side panel
  const attach = async (targetId) => (await send("Target.attachToTarget", { targetId, flatten: true })).sessionId;
  const evaluate = async (sessionId, expression) => {
    const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true }, sessionId);
    if (r.exceptionDetails) throw new Error(`evaluate: ${r.exceptionDetails.exception?.description || r.exceptionDetails.text}`);
    return r.result.value;
  };
  const close = () => ws.close();
  return { send, targets, attach, evaluate, close };
}

export const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// polls until fn gives something truthy or the time runs out
export async function waitFor(what, fn, ms = 15000) {
  const end = Date.now() + ms;
  for (;;) {
    const v = await fn();
    if (v) return v;
    if (Date.now() > end) throw new Error(`timed out waiting for ${what}`);
    await sleep(200);
  }
}
