import { param } from "./router.svelte";

/** focusable scrolls to and highlights the element when the address says ?focus=key. */
export function focusable(key: string) {
  return (el: HTMLElement) => {
    if (param("focus") !== key) return;
    el.classList.add("fix-target");
    requestAnimationFrame(() => el.scrollIntoView({ block: "center" }));
    return () => el.classList.remove("fix-target");
  };
}
