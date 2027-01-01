import { afterEach, describe, expect, test } from "bun:test";
import { request, setTransport } from "./transport";

const realFetch = globalThis.fetch;
afterEach(() => {
  globalThis.fetch = realFetch;
  setTransport(null);
});

describe("request", () => {
  test("uses fetch by default", async () => {
    const seen: string[] = [];
    globalThis.fetch = (async (path: string) => {
      seen.push(path);
      return new Response("from fetch");
    }) as unknown as typeof fetch;
    const res = await request("/api/meta");
    expect(await res.text()).toBe("from fetch");
    expect(seen).toEqual(["/api/meta"]);
  });

  test("uses the replacement once one is set, and passes the request through", async () => {
    let fetched = false;
    globalThis.fetch = (async () => {
      fetched = true;
      return new Response("from fetch");
    }) as unknown as typeof fetch;
    const seen: [string, RequestInit | undefined][] = [];
    setTransport(async (path, init) => {
      seen.push([path, init]);
      return new Response("from worker");
    });
    const init = { method: "POST", body: "{}" };
    const res = await request("/api/whatif", init);
    expect(await res.text()).toBe("from worker");
    expect(seen).toEqual([["/api/whatif", init]]);
    expect(fetched).toBe(false);
  });

  test("setTransport(null) goes back to fetch", async () => {
    globalThis.fetch = (async () => new Response("from fetch")) as unknown as typeof fetch;
    setTransport(async () => new Response("from worker"));
    setTransport(null);
    expect(await (await request("/api/meta")).text()).toBe("from fetch");
  });
});
