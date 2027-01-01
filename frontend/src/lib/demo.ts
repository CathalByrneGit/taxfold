/** DEMO is true in the browser demo's build (`vite build --mode demo`): the
 * app then talks to taxfold running in a Web Worker, not to a server. */
export const DEMO: boolean = import.meta.env.MODE === "demo";
