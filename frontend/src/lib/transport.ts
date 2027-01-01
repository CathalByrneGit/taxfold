// The one place a request leaves the app. Normally that is fetch; the browser
// demo swaps in a function that sends the request to its Web Worker.

export type Transport = (path: string, init?: RequestInit) => Promise<Response>;

let current: Transport | null = null;

/** setTransport replaces fetch for every request the app makes; null puts fetch back. */
export function setTransport(t: Transport | null): void {
  current = t;
}

/** request sends one API request. */
export function request(path: string, init?: RequestInit): Promise<Response> {
  return current ? current(path, init) : fetch(path, init);
}
