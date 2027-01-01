// Starts the browser demo: downloads taxfold (as WebAssembly) into a Web
// Worker, shows progress, and points every request the app makes at it. The
// app mounts only after this resolves.

import { mount } from "svelte";
import { setTransport } from "../lib/transport";
import { connectWorker } from "./client";
import DemoStart from "./DemoStart.svelte";

/** startDemo resolves when the app can mount. If the demo cannot start it shows why and never resolves. */
export async function startDemo(target: HTMLElement): Promise<void> {
  const screen = mount(DemoStart, { target });
  // The version on every file the worker loads keeps an update from mixing old and new.
  const url = new URL("worker.js", document.baseURI);
  url.searchParams.set("v", __DEMO_VERSION__);
  try {
    const transport = await connectWorker(new Worker(url), screen.progress, () => {
      // The worker stopped after the app was showing: replace the app.
      target.replaceChildren();
      mount(DemoStart, { target }).fail();
    });
    setTransport(transport);
  } catch {
    screen.fail();
    await new Promise<never>(() => {});
  }
  target.replaceChildren();
}
