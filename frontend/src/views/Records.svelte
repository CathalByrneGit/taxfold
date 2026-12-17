<script lang="ts">
  import { Button, Checkbox, Chip, EmptyState, Notice, SearchInput, SelectDropdown, Spinner, Table, TableHeaderCell, TableSort, Tabs } from "@kenn-io/kit-ui";
  import { get, money, post, qty, type RecordsView, type TaxRecord, type Trade } from "../lib/api";
  import { param, setParam } from "../lib/router.svelte";

  let { years, onqueued }: { years: number[]; onqueued: () => void } = $props();

  // Records opens on every year and narrows with its own filter, separate
  // from the tax year the other pages work on.
  const year = $derived(param("in") || "all");
  const yearFilter = $derived([{ value: "all", label: "All years" }, ...years.map((y) => ({ value: String(y), label: String(y) }))]);

  let view = $state<RecordsView | null>(null);
  let error = $state("");
  let query = $state("");
  let selected = $state<TaxRecord | null>(null);
  let newKind = $state("");
  let msg = $state("");
  const kind = $derived(param("kind") ?? "");

  function load() {
    get<RecordsView>(`/api/records?year=${year}${kind ? `&kind=${kind}` : ""}`)
      .then((v) => {
        view = v;
        if (selected) selected = v.records.find((r) => r.id === selected!.id) ?? null;
      })
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  const sorter = new TableSort<TaxRecord>(
    {
      date: (r) => r.date,
      inst: (r) => r.institution,
      desc: (r) => r.description.toLowerCase(),
      amount: (r) => r.amount.Minor,
      kind: (r) => r.kind,
    },
    { key: "date", direction: "asc" },
  );
  const visible = $derived.by(() => {
    const q = query.trim().toLowerCase();
    const rows = (view?.records ?? []).filter((r) => !q || [r.description, r.institution, r.kind, r.date].join(" ").toLowerCase().includes(q));
    return sorter.sort(rows);
  });
  const kindOptions = $derived([{ value: "", label: "All kinds" }, ...(view?.kinds ?? []).map((k) => ({ value: k, label: k }))]);

  // Trades have their own tab and filters. Staking rewards can outnumber
  // real trades a hundred to one, so they are hidden until asked for.
  const tab = $derived(param("tab") === "trades" ? "trades" : "cash");
  let tradeQuery = $state("");
  let assetClass = $state("");
  let side = $state("");
  let showRewards = $state(false);
  const classOf = (t: Trade) => t.class || "share";
  const name = (asset: string) => view?.names[asset] ?? asset;
  const rewards = $derived((view?.trades ?? []).filter((t) => t.side === "reward").length);
  const tradeSorter = new TableSort<Trade>(
    {
      date: (t) => t.date,
      asset: (t) => name(t.asset).toLowerCase(),
      side: (t) => t.side,
      qty: (t) => t.qty,
      total: (t) => t.total.Minor,
    },
    { key: "date", direction: "asc" },
  );
  const visibleTrades = $derived.by(() => {
    const q = tradeQuery.trim().toLowerCase();
    const rows = (view?.trades ?? []).filter(
      (t) =>
        (showRewards || t.side !== "reward") &&
        (!assetClass || classOf(t) === assetClass) &&
        (!side || t.side === side) &&
        (!q || [name(t.asset), t.asset, t.date].join(" ").toLowerCase().includes(q)),
    );
    return tradeSorter.sort(rows);
  });
  const classOptions = [
    { value: "", label: "Shares, funds and crypto" },
    { value: "share", label: "Shares" },
    { value: "fund", label: "Funds and ETFs" },
    { value: "crypto", label: "Crypto" },
  ];
  const sideOptions = $derived([
    { value: "", label: "Buys and sells" },
    ...[...new Set((view?.trades ?? []).map((t) => t.side))].filter((s) => s !== "reward" || showRewards).sort().map((s) => ({ value: s, label: s })),
  ]);

  // A warning about one trade links here: show that asset, with the trade marked.
  const linked = $derived(param("trade"));
  let shownLink = "";
  $effect(() => {
    const t = view?.trades.find((x) => x.id === linked);
    if (!t || t.id === shownLink) return;
    shownLink = t.id;
    tradeQuery = t.asset;
    assetClass = "";
    side = "";
    if (t.side === "reward") showRewards = true;
  });
  const reveal = (id: string) => (el: HTMLElement) => {
    if (id === linked) requestAnimationFrame(() => el.scrollIntoView({ block: "center" }));
  };

  function select(r: TaxRecord) {
    selected = selected?.id === r.id ? null : r;
    newKind = selected ? (view?.queued[selected.id] ?? selected.kind) : "";
    msg = "";
  }

  async function queue() {
    if (!selected) return;
    try {
      await post("/api/records/kind", { id: selected.id, kind: newKind });
      msg = `Queued: ${selected.kind} → ${newKind}. Apply it on the Review page.`;
      onqueued();
      load();
    } catch (e) {
      msg = (e as Error).message;
    }
  }
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !view}
  <Spinner />
{:else}
  <div class="layout" class:with-detail={selected}>
    <div class="main">
      <Tabs
        ariaLabel="Records or trades"
        tabs={[{ id: "cash", label: "Cash" }, { id: "trades", label: "Trades" }]}
        value={tab}
        onchange={(id: string) => {
          selected = null;
          setParam("tab", id === "trades" ? id : null);
        }}
      />
      {#if tab === "cash"}
      <p class="muted small">Money in and out: interest, dividends, fees, transfers.</p>
      <div class="filters">
        <SearchInput bind:value={query} placeholder="Search descriptions, institutions, kinds" />
        <SelectDropdown title="Year" options={yearFilter} value={year} onchange={(v: string) => setParam("in", v === "all" ? null : v)} />
        <SelectDropdown title="Kind" options={kindOptions} value={kind} onchange={(v: string) => setParam("kind", v)} />
      </div>
      {#if visible.length}
        <Table ariaLabel="Records" stickyHeader>
          {#snippet header()}
            <TableHeaderCell label="Date" sort={sorter} column="date" />
            <TableHeaderCell label="Institution" sort={sorter} column="inst" />
            <TableHeaderCell label="Description" sort={sorter} column="desc" />
            <TableHeaderCell label="Amount" numeric sort={sorter} column="amount" />
            <TableHeaderCell label="Kind" sort={sorter} column="kind" />
          {/snippet}
          {#each visible as r (r.id)}
            <tr class="clickable" class:selected={selected?.id === r.id} onclick={() => select(r)}>
              <td class="nowrap">{r.date}</td>
              <td>{r.institution}</td>
              <td>{r.description}</td>
              <td class="num">{money(r.amount)}</td>
              <td>
                <Chip size="sm" tone={r.kind === "unknown" ? "warning" : "neutral"}>{r.kind}</Chip>
                {#if view.queued[r.id]}<Chip size="sm" tone="info">→ {view.queued[r.id]}</Chip>{/if}
              </td>
            </tr>
          {/each}
        </Table>
        <p class="muted small">{visible.length} of {view.records.length} records. Select one to change its kind.</p>
      {:else}
        <EmptyState title="No records" description="Nothing matches, or nothing is imported yet." />
      {/if}

      {:else}
      <p class="muted small">Shares, funds and crypto you bought or sold.</p>
      <div class="filters">
        <SearchInput bind:value={tradeQuery} placeholder="Search by name, ticker or ISIN" />
        <SelectDropdown title="Year" options={yearFilter} value={year} onchange={(v: string) => setParam("in", v === "all" ? null : v)} />
        <SelectDropdown title="Type" options={classOptions} value={assetClass} onchange={(v: string) => (assetClass = v)} />
        <SelectDropdown title="Side" options={sideOptions} value={side} onchange={(v: string) => (side = v)} />
        {#if rewards}
          <Checkbox bind:checked={showRewards} label={`Show staking rewards (${rewards.toLocaleString()})`} onchange={(on: boolean) => { if (!on && side === "reward") side = ""; }} />
        {/if}
      </div>
      {#if visibleTrades.length}
        <Table ariaLabel="Trades" stickyHeader>
          {#snippet header()}
            <TableHeaderCell label="Date" sort={tradeSorter} column="date" />
            <TableHeaderCell label="Asset" sort={tradeSorter} column="asset" />
            <TableHeaderCell label="Side" sort={tradeSorter} column="side" />
            <TableHeaderCell label="Quantity" numeric sort={tradeSorter} column="qty" />
            <TableHeaderCell label="Total" numeric sort={tradeSorter} column="total" />
          {/snippet}
          {#each visibleTrades as t (t.id)}
            <tr class:selected={t.id === linked} {@attach reveal(t.id)}>
              <td class="nowrap">{t.date}</td>
              <td>
                {name(t.asset) + (t.from ? ` (from ${t.from})` : "")}
                {#if view.names[t.asset]}<div class="muted small">{t.asset}</div>{/if}
              </td>
              <td>
                {t.side}
                {#if t.scheme}<Chip size="sm" tone="info">{t.scheme === "rsu" ? "RSU" : "ESPP"}</Chip>{/if}
              </td>
              <td class="num">{qty(t.qty)}</td>
              <td class="num">
                {money(t.total)}
                {#if t.scheme && t.paid}<div class="muted small">market value; you paid {money(t.paid)}</div>{/if}
              </td>
            </tr>
          {/each}
        </Table>
        <p class="muted small">{visibleTrades.length} of {view.trades.length} trades.</p>
      {:else}
        <EmptyState title="No trades" description="Nothing matches, or nothing is imported yet." />
      {/if}
      {/if}
    </div>

    {#if selected}
      <aside class="detail" aria-label="Record">
        <h2>{selected.description}</h2>
        <p class="amount num">{money(selected.amount)}</p>
        <dl>
          <dt>Date</dt><dd>{selected.date}</dd>
          <dt>Institution</dt><dd>{selected.institution}{selected.account ? ` · ${selected.account}` : ""}</dd>
          <dt>Kind</dt><dd>{selected.kind} <span class="muted small">({selected.kind_by || "rule"})</span></dd>
          {#if selected.withheld.Minor}<dt>Tax withheld</dt><dd>{money(selected.withheld)}</dd>{/if}
          {#if selected.balance}<dt>Balance after</dt><dd>{money(selected.balance)}</dd>{/if}
          <dt>Source</dt><dd class="small">{selected.profile}, row {selected.row} of file {selected.file_hash.slice(0, 12)}</dd>
        </dl>
        <div class="change">
          <SelectDropdown title="New kind" options={view.kinds.map((k) => ({ value: k, label: k }))} value={newKind} onchange={(v: string) => (newKind = v)} />
          <Button tone="info" surface="solid" label="Queue change" disabled={newKind === selected.kind && !view.queued[selected.id]} onclick={queue} />
        </div>
        {#if msg}<p class="small">{msg}</p>{/if}
        <p class="muted small">Changes are queued, not applied: review and apply them together on the Review page.</p>
      </aside>
    {/if}
  </div>
{/if}

<style>
  .layout {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--space-7);
  }
  .layout.with-detail {
    grid-template-columns: minmax(0, 1fr) clamp(280px, 28vw, 380px);
  }
  .main {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    min-width: 0;
  }
  .filters {
    display: flex;
    gap: var(--space-4);
    align-items: center;
    flex-wrap: wrap;
  }
  h2 {
    font-size: var(--font-size-md);
    margin-top: var(--space-5);
  }
  .clickable {
    cursor: pointer;
  }
  .selected {
    background: var(--selected-bg);
  }
  .nowrap {
    white-space: nowrap;
  }
  .detail {
    position: sticky;
    top: 0;
    align-self: start;
    border-left: 1px solid var(--border-muted);
    padding-left: var(--space-6);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  .amount {
    font-size: var(--font-size-xl);
    text-align: left;
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--space-2) var(--space-5);
    margin: 0;
  }
  dt {
    color: var(--text-muted);
  }
  dd {
    margin: 0;
  }
  .change {
    display: flex;
    gap: var(--space-4);
    align-items: center;
    flex-wrap: wrap;
  }
  @media (max-width: 900px) {
    .layout.with-detail {
      grid-template-columns: minmax(0, 1fr);
    }
    .detail {
      position: static;
      border-left: 0;
      padding-left: 0;
    }
  }
</style>
