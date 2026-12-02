import "@kenn-io/kit-ui/theme.css";
import "./app.css";
import { initTheme } from "@kenn-io/kit-ui";
import { mount } from "svelte";
import App from "./App.svelte";

initTheme();

const target = document.getElementById("app");
if (!target) throw new Error("missing #app");
mount(App, { target });
