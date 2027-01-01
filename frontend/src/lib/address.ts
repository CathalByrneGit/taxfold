// Where the app keeps "which page am I on". A normal install uses the path
// and query (the server answers every path with the app). The browser demo
// lives on a static host that cannot, so it keeps the page in the hash:
// /taxfold/demo/#/plan?year=2026. That makes reloads and links work.

export interface Location {
  pathname: string;
  search: string;
  hash: string;
}

export interface Address {
  path: string;
  search: string;
}

/** readAddress returns the app page the browser's address points at. */
export function readAddress(loc: Location, demo: boolean): Address {
  if (!demo) return { path: loc.pathname, search: loc.search };
  const h = loc.hash.replace(/^#/, "");
  if (!h) return { path: "/", search: "" };
  const q = h.indexOf("?");
  const path = q < 0 ? h : h.slice(0, q);
  return { path: path.startsWith("/") ? path : "/" + path, search: q < 0 ? "" : h.slice(q) };
}

/** writeAddress returns the address (relative to the document) for an app page. */
export function writeAddress(path: string, search: string, demo: boolean): string {
  return demo ? `#${path}${search}` : path + search;
}
