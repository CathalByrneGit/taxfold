// The demo's Web Worker: downloads taxfold (compiled to WebAssembly), cuts
// off the network, starts it, and passes requests between the page and it.
//
// Messages, page -> worker:
//   {type:"request", id, method, path, headers, body}   body: ArrayBuffer | null
// worker -> page:
//   {type:"progress", loaded, total}      bytes
//   {type:"ready"}
//   {type:"failed", message}
//   {type:"response", id, status, headers, body}
"use strict";

// Every file the worker loads carries the build version the page was started
// with (?v=...), so an update never mixes old and new files.
const version = new URL(self.location.href).searchParams.get("v");
const tag = version ? "?v=" + encodeURIComponent(version) : "";

// memfs.js must come before wasm_exec.js, which otherwise installs a file
// system that refuses everything.
importScripts("memfs.js" + tag, "wasm_exec.js" + tag);

const realFetch = self.fetch.bind(self);
const send = (message, transfer) => self.postMessage(message, transfer || []);
const fail = (message) => send({ type: "failed", message: String(message) });

// Go calls this to answer the page.
globalThis.taxfoldPost = (message) => {
  send(message, message.type === "response" && message.body ? [message.body] : []);
};

// Downloads the program, reporting progress in bytes.
async function download() {
  const response = await realFetch("taxfold.wasm.bin" + tag);
  if (!response.ok) throw new Error("download failed: " + response.status);
  const total = Number(response.headers.get("content-length")) || 0;
  const chunks = [];
  let loaded = 0;
  const reader = response.body.getReader();
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    chunks.push(value);
    loaded += value.length;
    send({ type: "progress", loaded, total: Math.max(total, loaded) });
  }
  const bytes = new Uint8Array(loaded);
  let at = 0;
  for (const c of chunks) {
    bytes.set(c, at);
    at += c.length;
  }
  return bytes;
}

// The program is shipped gzipped so it does not depend on the host to compress
// it. If the server already unpacked it, the bytes are used as they are.
async function unpack(bytes) {
  if (bytes.length > 2 && bytes[0] === 0x1f && bytes[1] === 0x8b) {
    const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream("gzip"));
    return new Uint8Array(await new Response(stream).arrayBuffer());
  }
  return bytes;
}

// After this nothing in the worker can reach the network. Go's HTTP client
// uses fetch under WebAssembly; the rest are closed as well.
function cutOffNetwork() {
  const refuse = () => {
    throw new Error("The browser demo makes no network requests.");
  };
  self.fetch = () => Promise.reject(new Error("The browser demo makes no network requests."));
  for (const name of ["XMLHttpRequest", "WebSocket", "EventSource", "importScripts"]) {
    try {
      Object.defineProperty(self, name, { value: refuse, configurable: true, writable: true });
    } catch (e) {
      self[name] = refuse;
    }
  }
  if (self.navigator && self.navigator.sendBeacon) {
    try {
      self.navigator.sendBeacon = () => false;
    } catch (e) {
      // read-only here; fetch is the route Go uses
    }
  }
}

self.onmessage = (event) => {
  const m = event.data;
  if (!m || m.type !== "request") return;
  const headers = JSON.stringify(m.headers || {});
  const body = m.body ? new Uint8Array(m.body) : null;
  globalThis.taxfoldRequest(m.id, m.method, m.path, headers, body);
};

(async () => {
  const go = new Go();
  const program = await unpack(await download());
  const { instance } = await WebAssembly.instantiate(program, go.importObject);
  cutOffNetwork();
  // run() resolves only if the program exits, which it should not.
  go.run(instance).then(
    () => fail("The demo stopped."),
    (e) => fail("The demo stopped: " + e),
  );
})().catch(fail);
