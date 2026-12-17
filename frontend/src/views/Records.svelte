<script lang="ts">
  import { Button, Checkbox, Chip, EmptyState, Notice, SearchInput, SelectDropdown, Spinner, Table, TableHeaderCell, TableSort, Tabs, TextInput } from "@kenn-io/kit-ui";
  import { get, money, post, qty, type Amount, type RecordsView, type TaxRecord, type Trade } from "../lib/api";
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
    { value: "", label: "Shares, funds, crypto and metals" },
    { value: "share", label: "Shares" },
    { value: "fund", label: "Funds and ETFs" },
    { value: "crypto", label: "Crypto" },
    { value: "commodity", label: "Gold and other metals" },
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

  // Editing a trade lays a correction over it; the imported trade is kept.
  let selectedId = $state<string | null>(null);
  const selectedTrade = $derived(tab === "trades" ? (view?.trades.find((t) => t.id === selectedId) ?? null) : null);
  const blank = { side: "", qty: "", total: "", class: "", note: "" };
  let form = $state({ ...blank });
  let start = { ...blank };
  let tradeMsg = $state<{ ok: boolean; text: string } | null>(null);
  const plain = (n: number, places: number) => {
    const s = String(Math.abs(n)).padStart(places + 1, "0");
    return `${s.slice(0, -places)}.${s.slice(-places)}`;
  };
  function fill(t: Trade) {
    const e = view?.edits[t.id];
    start = {
      side: e?.side ?? t.side,
      qty: plain(t.qty, 8).replace(/\.?0+$/, ""),
      total: t.total.Currency === "EUR" ? plain(t.total.Minor, 2) : "",
      class: classOf(t),
      note: e?.note ?? "",
    };
    form = { ...start };
  }
  function selectTrade(t: Trade) {
    selectedId = selectedId === t.id ? null : t.id;
    tradeMsg = null;
    if (selectedId) fill(t);
  }
  const editSides = [
    { value: "buy", label: "A purchase" },
    { value: "sell", label: "A sale (or I paid someone with it)" },
    { value: "reward", label: "A staking reward" },
    { value: "action", label: "A move between my own wallets" },
    { value: "exclude", label: "Leave it out completely" },
  ];
  const sideChoices = $derived(editSides.some((o) => o.value === form.side) ? editSides : [...editSides, { value: form.side, label: form.side }]);
  async function saveTrade() {
    if (!selectedTrade) return;
    tradeMsg = null;
    const changed = (k: keyof typeof blank) => (form[k] !== start[k] ? form[k] : "");
    try {
      await post("/api/trades/edit", { trade_id: selectedTrade.id, side: form.side, qty: changed("qty"), total: changed("total"), class: changed("class"), note: form.note });
      tradeMsg = { ok: true, text: "Saved. Your figures use this from now on." };
      reloadTrade();
    } catch (e) {
      tradeMsg = { ok: false, text: (e as Error).message };
    }
  }
  async function undoTrade() {
    const e = selectedTrade && view?.edits[selectedTrade.id];
    if (!e) return;
    tradeMsg = null;
    try {
      await post("/api/values/remove", { id: e.id });
      tradeMsg = { ok: true, text: "Back to how it was imported." };
      reloadTrade();
    } catch (err) {
      tradeMsg = { ok: false, text: (err as Error).message };
    }
  }
  // Metals purchases from Revolut have no euro amount. Yahoo's close on the
  // purchase date gives an estimate, shown first and saved only if you say so.
  interface Estimate { trade_id: string; asset: string; date: string; ounces: string; symbol: string; price_date: string; usd_per_oz: string; rate: string; total: Amount }
  const noCost = $derived((view?.trades ?? []).filter((t) => t.class === "commodity" && t.side === "buy" && t.total.Minor === 0 && !view?.edits[t.id]).length);
  let estimates = $state<Estimate[] | null>(null);
  let estimating = $state(false);
  let estimateMsg = $state<{ ok: boolean; text: string } | null>(null);
  async function estimateCosts(apply: boolean) {
    estimating = true;
    estimateMsg = null;
    try {
      const r = await post<{ estimates: Estimate[]; applied: boolean }>("/api/metals/costs", { apply });
      estimates = apply ? null : r.estimates;
      if (apply) {
        estimateMsg = { ok: true, text: `Saved ${r.estimates.length} estimates. Each is an edit you can remove by selecting the trade.` };
        reloadTrade();
      }
    } catch (e) {
      estimateMsg = { ok: false, text: (e as Error).message };
    }
    estimating = false;
  }
  function reloadTrade() {
    get<RecordsView>(`/api/records?year=${year}${kind ? `&kind=${kind}` : ""}`)
      .then((v) => {
        view = v;
        onqueued();
        const t = v.trades.find((x) => x.id === selectedId);
        if (t) fill(t);
      })
      .catch((e: Error) => (error = e.message));
  }

  // A finding about one payment links here: open that payment.
  let shownRecord = "";
  $effect(() => {
    const r = view?.records.find((x) => x.id === param("record"));
    if (!r || r.id === shownRecord) return;
    shownRecord = r.id;
    selected = r;
    newKind = view?.queued[r.id] ?? r.kind;
  });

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
  <div class="layout" class:with-detail={selected || selectedTrade}>
    <div class="main">
      <Tabs
        ariaLabel="Records or trades"
        tabs={[{ id: "cash", label: "Cash" }, { id: "trades", label: "Trades" }]}
        value={tab}
        onchange={(id: string) => {
          selected = null;
          selectedId = null;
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
      <p class="muted small">Shares, funds, crypto and metals you bought or sold.</p>
      {#if noCost > 0 || estimates}
        <Notice tone="warning" variant="inline" title={`${noCost} metals ${noCost === 1 ? "purchase has" : "purchases have"} no cost`}
          message="Revolut's export has no euro amounts for gold or silver, so these count as free until you enter what you paid. You can estimate each from Yahoo's closing price on the purchase day and the ECB rate for that day. It is an estimate, not what you paid." />
        {#if estimates}
          <div class="estimates">
          <Table ariaLabel="Estimated costs">
            {#snippet header()}
              <TableHeaderCell label="Bought" />
              <TableHeaderCell label="Ounces" numeric />
              <TableHeaderCell label="Close (USD per oz)" numeric />
              <TableHeaderCell label="Estimated cost" numeric />
            {/snippet}
            {#each estimates as e (e.trade_id)}
              <tr><td>{e.date} {e.asset}</td><td class="num">{e.ounces}</td><td class="num">{e.usd_per_oz} on {e.price_date} ({e.symbol})</td><td class="num">{money(e.total)}</td></tr>
            {/each}
          </Table>
          </div>
          <div><Button tone="info" surface="solid" busy={estimating} label="Save these estimates" onclick={() => estimateCosts(true)} /></div>
        {:else}
          <div><Button busy={estimating} label="Estimate costs from Yahoo prices" onclick={() => estimateCosts(false)} /></div>
        {/if}
      {/if}
      {#if estimateMsg}<Notice tone={estimateMsg.ok ? "success" : "error"} variant="inline" message={estimateMsg.text} />{/if}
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
            <tr class="clickable" class:selected={selectedId ? t.id === selectedId : t.id === linked} onclick={() => selectTrade(t)} {@attach reveal(t.id)}>
              <td class="nowrap">{t.date}</td>
              <td>
                {name(t.asset) + (t.from ? ` (from ${t.from})` : "")}
                {#if view.names[t.asset]}<div class="muted small">{t.asset}</div>{/if}
              </td>
              <td>
                {view.edits[t.id]?.side === "exclude" ? "left out" : t.side}
                {#if view.edits[t.id]}<Chip size="sm" tone="info">edited</Chip>{/if}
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
        <p class="muted small">{visibleTrades.length} of {view.trades.length} trades. Select one to change it.</p>
      {:else}
        <EmptyState title="No trades" description="Nothing matches, or nothing is imported yet." />
      {/if}
      {/if}
    </div>

    {#if selectedTrade}
      <aside class="detail" aria-label="Trade">
        <h2>{name(selectedTrade.asset)} · {selectedTrade.date}</h2>
        <label>What was this?
          <SelectDropdown title="What was this?" options={sideChoices} value={form.side} onchange={(v: string) => (form.side = v)} />
        </label>
        {#if form.side !== "exclude"}
          <label>Quantity<TextInput bind:value={form.qty} /></label>
          <label>Total in euro{#if selectedTrade.total.Currency !== "EUR"} <span class="muted small">imported as {money(selectedTrade.total)}; leave empty to keep that</span>{/if}
            <TextInput bind:value={form.total} placeholder="61.20" />
          </label>
          <label>Type
            <SelectDropdown title="Type" options={classOptions.slice(1)} value={form.class} onchange={(v: string) => (form.class = v)} />
          </label>
        {/if}
        <label>Note <span class="muted small">optional: why you changed it</span><TextInput bind:value={form.note} /></label>
        <div class="change">
          <Button tone="info" surface="solid" label="Save change" onclick={saveTrade} />
          {#if view.edits[selectedTrade.id]}<Button label="Undo my change" onclick={undoTrade} />{/if}
          <Button label="Close" onclick={() => (selectedId = null)} />
        </div>
        {#if tradeMsg}<Notice tone={tradeMsg.ok ? "success" : "error"} variant="inline" message={tradeMsg.text} />{/if}
        <p class="muted small">Your imported file is not changed. You can undo this any time.</p>
      </aside>
    {/if}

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
  /* The kit's Table grows to fill its parent; this one should only be as tall as its rows. */
  .estimates {
    flex: none;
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
  .detail label {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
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
