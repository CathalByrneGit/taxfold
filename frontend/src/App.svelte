<script lang="ts">
  import { AppSidebar, Notice, SelectDropdown, ThemeToggle, TopBar, type SidebarGroup } from "@kenn-io/kit-ui";
  import {
    BookOpen,
    Calendar,
    ChartColumn,
    ChartPie,
    ChartLine,
    ClipboardList,
    Download,
    FileText,
    List,
    ListChecks,
    PenLine,
    Receipt,
    Search,
    Settings as SettingsIcon,
    Sparkles,
    Tag,
    Wallet,
  } from "@lucide/svelte";
  import { onMount, type Component } from "svelte";
  import { get, type Meta } from "./lib/api";
  import { today } from "./lib/demo";
  import { initRouter, navigate, param, route, setParam } from "./lib/router.svelte";
  import Ask from "./views/Ask.svelte";
  import Checklist from "./views/Checklist.svelte";
  import Checks from "./views/Checks.svelte";
  import Sheet from "./views/Sheet.svelte";
  import Reliefs from "./views/Reliefs.svelte";
  import Deadlines from "./views/Deadlines.svelte";
  import Explore from "./views/Explore.svelte";
  import Formats from "./views/Formats.svelte";
  import Glossary from "./views/Glossary.svelte";
  import Import from "./views/Import.svelte";
  import Income from "./views/Income.svelte";
  import Plan from "./views/Plan.svelte";
  import Records from "./views/Records.svelte";
  import Review from "./views/Review.svelte";
  import Settings from "./views/Settings.svelte";
  import Summary from "./views/Summary.svelte";
  import Values from "./views/Values.svelte";

  // The demo build passes a banner to show above everything (see main.ts).
  let { banner: Banner }: { banner?: Component } = $props();

  let meta = $state<Meta | null>(null);
  let error = $state("");

  // Reloads the years and the review count after anything that changes them.
  function refresh() {
    get<Meta>("/api/meta")
      .then((m) => (meta = m))
      .catch((e: Error) => (error = e.message));
  }

  onMount(() => {
    const stop = initRouter();
    refresh();
    return stop;
  });

  const year = $derived(Number(param("year")) || meta?.year || 0);
  const q = $derived(year ? `?year=${year}` : "");

  interface PageDef {
    id: string;
    label: string;
    path: string;
    icon: typeof ListChecks;
  }
  const pages: PageDef[] = $derived([
    { id: "ask", label: "Ask", path: "/ask", icon: Sparkles },
    { id: "checklist", label: "Checklist", path: "/", icon: ListChecks },
    { id: "sheet", label: "Filing sheet", path: "/sheet", icon: ClipboardList },
    { id: "reliefs", label: "Credits and reliefs", path: "/reliefs", icon: Receipt },
    { id: "income", label: "Income", path: "/income", icon: Wallet },
    { id: "records", label: "Records", path: "/records", icon: List },
    { id: "review", label: meta?.queued ? `Review (${meta.queued})` : "Review", path: "/review", icon: PenLine },
    { id: "deadlines", label: "Deadlines", path: "/deadlines", icon: Calendar },
    { id: "plan", label: "Plan", path: "/plan", icon: ChartLine },
    { id: "summary", label: "Year by year", path: "/summary", icon: ChartColumn },
    { id: "explore", label: "Explore", path: "/explore", icon: ChartPie },
    { id: "checks", label: "Checks", path: "/checks", icon: Search },
    { id: "import", label: "Import", path: "/import", icon: Download },
    { id: "settings", label: "Settings", path: "/settings", icon: SettingsIcon },
    { id: "values", label: "Values", path: "/values", icon: Tag },
    { id: "formats", label: "Formats", path: "/formats", icon: FileText },
    { id: "glossary", label: "Glossary", path: "/glossary", icon: BookOpen },
  ]);
  const section = (id: string) => {
    const p = pages.find((x) => x.id === id)!;
    return { id: p.id, label: p.label, href: p.path + q, icon: p.icon, viewRuns: [] };
  };
  const groups: SidebarGroup[] = $derived([
    { label: "Assistant", sections: ["ask"].map(section) },
    { label: year ? `Tax year ${year}` : "Tax year", sections: ["checklist", "sheet", "reliefs", "review", "plan", "checks"].map(section) },
    { label: "All years", sections: ["income", "records", "explore", "summary", "deadlines"].map(section) },
    { label: "Data", sections: ["import", "settings", "values", "formats"].map(section) },
    { label: "Help", sections: ["glossary"].map(section) },
  ]);
  const current = $derived(pages.find((p) => p.path === route.path) ?? pages[0]!);
  const location = $derived({ section: current.id, view: null });
  // Every year with data can be picked, plus the default; years without tax
  // rules say so, and the pages that compute tax explain instead of failing.
  const yearOptions = $derived(
    [...new Set([...(meta?.data_years ?? []), ...(meta?.years ?? [])])]
      .sort((a, b) => b - a)
      .map((y) => ({ value: String(y), label: meta?.rule_years.includes(y) ? String(y) : `${y} (no rules)` })),
  );
  const noRules = $derived(!!meta && !meta.rule_years.includes(year) && ["/", "/sheet", "/reliefs", "/plan"].includes(route.path));
</script>

{#snippet yearPicker()}
  {#if yearOptions.length > 1}
    <SelectDropdown
      title="Tax year"
      options={yearOptions}
      value={String(year)}
      onchange={(v: string) => setParam("year", v)}
    />
  {/if}
{/snippet}

<div class="frame">
{#if Banner}<Banner />{/if}
<div class="shell" class:stack={__DEMO__}>
  <AppSidebar {groups} {location} page={route.path + route.search} storageKey="taxfold-sidebar">
    {#snippet brand({ rail })}
      <div class="brand-row">
        <a class="brand" href={"/" + q}><span class="mark">tf</span>{#if !rail}<span>taxfold</span>{/if}</a>
        {#if !rail}{@render yearPicker()}{/if}
      </div>
    {/snippet}
    {#snippet narrowBar()}
      <div class="brand-row">
        <a class="brand" href={"/" + q}><span class="mark">tf</span><span>taxfold</span></a>
        {@render yearPicker()}
      </div>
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
        <strong class="title">{current.label + (year && ["checklist", "sheet", "reliefs", "plan", "checks"].includes(current.id) ? ` ${year}` : "")}</strong>
      {/snippet}
    </TopBar>
    <main class="workspace" class:flush={route.path === "/ask"}>
      {#if error}
        <Notice tone="error" title="taxfold could not load" message={error} />
      {:else if meta}
        {#if noRules}
          <Notice tone="info" title={`No tax rules for ${year} yet`}>
            <p>taxfold can work out tax for {meta.rule_years.join(" and ")}. Your {year} records and trades are still here.</p>
            <button type="button" class="linkish" onclick={() => navigate(`/records?year=${year}&in=${year}`)}>See {year} records</button>
          </Notice>
        {:else if route.path === "/sheet"}
          <Sheet {year} />
        {:else if route.path === "/glossary"}
          <Glossary />
        {:else if route.path === "/reliefs"}
          <Reliefs {year} />
        {:else if route.path === "/plan"}
          <Plan {year} />
        {:else if route.path === "/ask"}
          {#if year}<Ask {year} />{/if}
        {:else if route.path === "/explore"}
          <Explore {year} />
        {:else if route.path === "/summary"}
          <Summary />
        {:else if route.path === "/records"}
          <Records years={meta.data_years} onqueued={refresh} />
        {:else if route.path === "/review"}
          <Review {year} onqueued={refresh} />
        {:else if route.path === "/deadlines"}
          <Deadlines />
        {:else if route.path === "/checks"}
          <Checks {year} />
        {:else if route.path === "/import"}
          <Import onimported={refresh} />
        {:else if route.path === "/income"}
          <Income years={meta.rule_years.filter((y) => y <= today().getFullYear() + 1)} />
        {:else if route.path === "/settings"}
          <Settings />
        {:else if route.path === "/values"}
          <Values />
        {:else if route.path === "/formats"}
          <Formats />
        {:else if route.path === "/"}
          <Checklist {year} />
        {:else}
          <Notice tone="info" title="No such page" message="This address is not a page in taxfold.">
            <button type="button" class="linkish" onclick={() => navigate("/" + q)}>Go to the checklist</button>
          </Notice>
        {/if}
        {#if route.path !== "/ask"}<p class="notice muted small">{meta.notice}</p>{/if}
      {/if}
    </main>
  </div>
</div>
</div>

<style>
  .frame {
    display: flex;
    flex-direction: column;
    height: 100vh;
    height: 100dvh;
  }
  .shell {
    display: flex;
    flex: 1;
    min-height: 0;
  }
  /* Below kit-ui's "wide" breakpoint (900px) its sidebar becomes a top bar that
   * is a sibling of the page, so the two must stack. Only the demo does this
   * for now: the normal app lays them side by side at every width. */
  @media (max-width: 900px) {
    .shell.stack {
      flex-direction: column;
    }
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
  .workspace.flush {
    padding: 0;
    gap: 0;
    overflow: hidden;
  }
  .brand-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-4);
    width: 100%;
    min-width: 0;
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
