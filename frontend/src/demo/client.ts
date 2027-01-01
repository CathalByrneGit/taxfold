// The page's end of the conversation with the demo's Web Worker (worker.js).
// See frontend/demo/worker.js for the messages.

import type { Transport } from "../lib/transport";

interface Waiting {
  resolve: (r: Response) => void;
  reject: (e: Error) => void;
}

/**
 * connectWorker waits for the worker to report that taxfold has started and
 * returns a Transport that sends requests to it. onProgress reports the
 * program's download in bytes. It rejects if start-up fails; onFailed is
 * called if the worker stops after that.
 */
export function connectWorker(worker: Worker, onProgress: (loaded: number, total: number) => void, onFailed?: (message: string) => void): Promise<Transport> {
  return new Promise((resolve, reject) => {
    const waiting = new Map<string, Waiting>();
    let ready = false;
    let failure = "";
    let count = 0;

    const fail = (message: string) => {
      if (failure) return;
      failure = message;
      for (const w of waiting.values()) w.reject(new Error(message));
      waiting.clear();
      if (ready) onFailed?.(message);
      else reject(new Error(message));
    };

    worker.onmessage = (event: MessageEvent) => {
      const m = event.data as { type: string; [key: string]: unknown };
      switch (m.type) {
        case "progress":
          onProgress(m.loaded as number, m.total as number);
          break;
        case "ready":
          ready = true;
          resolve(transport);
          break;
        case "failed":
          fail(String(m.message));
          break;
        case "response": {
          const w = waiting.get(m.id as string);
          if (!w) break;
          waiting.delete(m.id as string);
          const status = m.status as number;
          // 204 and 304 must not have a body.
          w.resolve(new Response(status === 204 || status === 304 ? null : (m.body as ArrayBuffer), { status, headers: m.headers as Record<string, string> }));
          break;
        }
      }
    };
    worker.onerror = (e) => fail(e.message || "The demo stopped.");

    const transport: Transport = async (path, init) => {
      if (failure) throw new Error(failure);
      // A Request turns any body (JSON text, a multipart form) into bytes and
      // sets the headers that go with it, such as the multipart boundary.
      const req = new Request(new URL(path, document.baseURI), init);
      const body = req.body ? await req.arrayBuffer() : null;
      const id = `r${++count}`;
      return new Promise<Response>((res, rej) => {
        waiting.set(id, { resolve: res, reject: rej });
        init?.signal?.addEventListener("abort", () => {
          if (waiting.delete(id)) rej(new DOMException("Aborted", "AbortError"));
        });
        worker.postMessage({ type: "request", id, method: req.method, path, headers: Object.fromEntries(req.headers), body }, body ? [body] : []);
      });
    };
  });
}
