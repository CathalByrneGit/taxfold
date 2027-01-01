// A small History API router. Links are ordinary <a href> elements (the
// sidebar renders its own), so same-origin clicks are intercepted and the
// address bar updated without a page load. The server answers every app
// path with index.html. The browser demo has no such server, so it keeps the
// page in the hash instead (see address.ts).

import { readAddress, writeAddress } from "./address";
import { saveFile } from "./api";
import { DEMO } from "./demo";

const start = readAddress(location, DEMO);
export const route = $state({ path: start.path, search: start.search });

/** navigate moves to an app path such as "/records?range=7". */
export function navigate(href: string, replace = false): void {
  const u = new URL(href, location.origin);
  if (u.pathname + u.search === route.path + route.search) return;
  const to = writeAddress(u.pathname, u.search, DEMO);
  if (replace) history.replaceState(null, "", to);
  else history.pushState(null, "", to);
  route.path = u.pathname;
  route.search = u.search;
}

/** param reads a query parameter from the current address. */
export function param(name: string): string | null {
  return new URLSearchParams(route.search).get(name);
}

/** setParam changes one query parameter, replacing the history entry. */
export function setParam(name: string, value: string | null): void {
  const q = new URLSearchParams(route.search);
  if (value === null || value === "") q.delete(name);
  else q.set(name, value);
  const s = q.toString();
  navigate(route.path + (s ? `?${s}` : ""), true);
}

/** initRouter starts listening to link clicks and the back button. */
export function initRouter(): () => void {
  const onClick = (e: MouseEvent) => {
    if (e.defaultPrevented) return;
    const a = (e.target as Element | null)?.closest("a");
    if (!a || a.target) return;
    const u = new URL(a.href, location.href);
    if (u.origin !== location.origin) return;
    if (u.pathname.startsWith("/api/")) {
      // A download. Served by Go in a normal install: let the browser load it.
      // The demo has no such address, so fetch it from the worker and save it.
      if (!DEMO || e.button !== 0) return;
      e.preventDefault();
      const name = a.getAttribute("download") || u.pathname.split("/").pop() || "download";
      saveFile(u.pathname + u.search, name).catch((err) => alert(err instanceof Error ? err.message : String(err)));
      return;
    }
    if (a.hasAttribute("download")) return;
    // A new tab or window would open an address the demo's host does not have.
    // Everything in the demo opens in this tab.
    if (!DEMO && (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey)) return;
    e.preventDefault();
    navigate(u.pathname + u.search);
  };
  const onPop = () => {
    const at = readAddress(location, DEMO);
    route.path = at.path;
    route.search = at.search;
  };
  document.addEventListener("click", onClick);
  window.addEventListener("popstate", onPop);
  if (DEMO) {
    // Middle-clicks do not send "click"; a hash typed by hand is not a popstate everywhere.
    document.addEventListener("auxclick", onClick);
    window.addEventListener("hashchange", onPop);
  }
  return () => {
    document.removeEventListener("click", onClick);
    window.removeEventListener("popstate", onPop);
    document.removeEventListener("auxclick", onClick);
    window.removeEventListener("hashchange", onPop);
  };
}
