import "@kenn-io/kit-ui/theme.css";
import "./app.css";
import { initTheme } from "@kenn-io/kit-ui";
import { mount, type Component } from "svelte";
import App from "./App.svelte";

initTheme();

const target = document.getElementById("app");
if (!target) throw new Error("missing #app");

// In the demo build, taxfold starts in its worker first and the app gets a
// banner. __DEMO__ is a build-time constant, so none of this is in the normal app.
let banner: Component | undefined;
if (__DEMO__) {
  const { startDemo } = await import("./demo/start");
  await startDemo(target);
  banner = (await import("./demo/DemoBanner.svelte")).default;
}
mount(App, { target, props: { banner } });
