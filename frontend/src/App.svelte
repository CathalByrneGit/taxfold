<script lang="ts">
  import { AppSidebar, Notice, SelectDropdown, ThemeToggle, TopBar, type SidebarGroup } from "@kenn-io/kit-ui";
  import {
    Calendar,
    ChartColumn,
    ChartLine,
    Download,
    FileText,
    List,
    ListChecks,
    PenLine,
    Search,
    Settings,
    Tag,
  } from "@lucide/svelte";
  import { onMount } from "svelte";
  import { get, type Meta } from "./lib/api";
  import { initRouter, navigate, param, route, setParam } from "./lib/router.svelte";
  import Checklist from "./views/Checklist.svelte";
  import Plan from "./views/Plan.svelte";
  import Summary from "./views/Summary.svelte";

  let meta = $state<Meta | null>(null);
  let error = $state("");

  onMount(() => {
    const stop = initRouter();
    get<Meta>("/api/meta")
      .then((m) => (meta = m))
      .catch((e: Error) => (error = e.message));
    return stop;
  });

  const year = $derived(Number(param("year")) || meta?.year || 0);
  const q = $derived(year ? `?year=${year}` : "");

  // Pages ported to the new app route here; the rest open the classic pages
  // (served by Go, no JavaScript) until they are ported.
  interface PageDef {
    id: string;
    label: string;
    path: string;
    icon: typeof ListChecks;
    classic?: boolean;
  }
  const pages: PageDef[] = $derived([
    { id: "checklist", label: "Checklist", path: "/", icon: ListChecks },
    { id: "records", label: "Records", path: "/classic/records", icon: List, classic: true },
    { id: "review", label: meta?.queued ? `Review (${meta.queued})` : "Review", path: "/classic/review", icon: PenLine, classic: true },
    { id: "deadlines", label: "Deadlines", path: "/classic/deadlines", icon: Calendar, classic: true },
    { id: "plan", label: "Plan", path: "/plan", icon: ChartLine },
    { id: "summary", label: "Year by year", path: "/summary", icon: ChartColumn },
    { id: "checks", label: "Checks", path: "/classic/checks", icon: Search, classic: true },
    { id: "import", label: "Import", path: "/classic/import", icon: Download, classic: true },
    { id: "settings", label: "Settings", path: "/classic/settings", icon: Settings, classic: true },
    { id: "values", label: "Values", path: "/classic/values", icon: Tag, classic: true },
    { id: "formats", label: "Formats", path: "/classic/formats", icon: FileText, classic: true },
  ]);
  const section = (id: string) => {
    const p = pages.find((x) => x.id === id)!;
    return { id: p.id, label: p.label, href: p.path + q, icon: p.icon, viewRuns: [] };
  };
  const groups: SidebarGroup[] = $derived([
    { label: year ? `Tax year ${year}` : "Tax year", sections: ["checklist", "records", "review", "deadlines", "plan", "summary", "checks"].map(section) },
    { label: "Data", sections: ["import", "settings", "values", "formats"].map(section) },
  ]);
  const current = $derived(pages.find((p) => p.path === route.path) ?? pages[0]!);
  const location = $derived({ section: current.id, view: null });
  const yearOptions = $derived((meta?.years ?? []).map((y) => ({ value: String(y), label: String(y) })));
</script>

<div class="shell">
  <AppSidebar {groups} {location} page={route.path + route.search} storageKey="taxfold-sidebar">
    {#snippet brand({ rail })}
      <a class="brand" href={"/" + q}><span class="mark">tf</span>{#if !rail}<span>taxfold</span>{/if}</a>
    {/snippet}
    {#snippet narrowBar()}
      <a class="brand" href={"/" + q}><span class="mark">tf</span><span>taxfold</span></a>
    {/snippet}
    {#snippet footer({ rail })}
      <div class="side-footer" class:rail>
        {#if !rail}<span class="muted small">Ireland · local only<br />Not tax advice</span>{/if}
        <ThemeToggle size={rail ? "md" : "sm"} />
      </div>
    {/snippet}
  </AppSidebar>

  <div class="column">
    <TopBar>
      {#snippet left()}
        <strong class="title">{current.label + (year && current.id !== "summary" ? ` ${year}` : "")}</strong>
      {/snippet}
      {#snippet right()}
        {#if yearOptions.length > 1}
          <SelectDropdown
            title="Tax year"
            options={yearOptions}
            value={String(year)}
            onchange={(v: string) => setParam("year", v)}
          />
        {/if}
        <a class="small muted" href={"/classic/" + q}>Classic pages</a>
      {/snippet}
    </TopBar>
    <main class="workspace">
      {#if error}
        <Notice tone="error" title="taxfold could not load" message={error} />
      {:else if meta}
        {#if route.path === "/plan"}
          <Plan {year} />
        {:else if route.path === "/summary"}
          <Summary />
        {:else if route.path === "/"}
          <Checklist {year} />
        {:else}
          <Notice tone="info" title="Not in the new app yet" message="This page is still a classic page.">
            <a href={"/classic" + route.path + route.search}>Open it</a> or <button type="button" class="linkish" onclick={() => navigate("/" + q)}>go to the checklist</button>.
          </Notice>
        {/if}
        <p class="notice muted small">{meta.notice}</p>
      {/if}
    </main>
  </div>
</div>

<style>
  .shell {
    display: flex;
    height: 100vh;
    height: 100dvh;
  }
  .column {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .workspace {
    flex: 1;
    overflow: auto;
    padding: var(--space-6) var(--space-7);
    display: flex;
    flex-direction: column;
    gap: var(--space-6);
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: var(--space-4);
    color: var(--text-primary);
    font-weight: var(--font-weight-semibold);
    text-decoration: none;
  }
  .mark {
    display: inline-grid;
    place-items: center;
    width: 24px;
    height: 24px;
    border-radius: var(--radius-md);
    background: var(--accent-blue);
    color: var(--bg-surface);
    font-size: var(--font-size-xs);
  }
  .side-footer {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
  }
  .side-footer.rail {
    justify-content: center;
  }
  .title {
    font-size: var(--font-size-md);
  }
  .notice {
    margin-top: auto;
  }
  .linkish {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent-blue);
    font: inherit;
    cursor: pointer;
    text-decoration: underline;
  }
</style>
