/** DEMO is true in the browser demo's build (`vite build --mode demo`): the
 * app then talks to taxfold running in a Web Worker, not to a server. */
export const DEMO: boolean = typeof __DEMO__ !== "undefined" && __DEMO__;

/** The demo's fixed date: noon UTC on 1 December 2026, the same as
 * internal/demo's Today. With a live clock the demo would slowly fill with
 * overdue dates. */
export const DEMO_TODAY = new Date(Date.UTC(2026, 11, 1, 12));

/** today is the date the app treats as now: the demo's fixed date in the demo. */
export function today(): Date {
  return DEMO ? DEMO_TODAY : new Date();
}
