<script lang="ts">
  import { focusable } from "../lib/focus";
  import { param } from "../lib/router.svelte";
  import { Button, Chip, Disclosure, EmptyState, Notice, SelectDropdown, SettingsSection, Spinner, Table, TableHeaderCell, TextInput } from "@kenn-io/kit-ui";
  import { get, post, type Value } from "../lib/api";

  let values = $state<Value[] | null>(null);
  let error = $state("");
  let msg = $state<{ ok: boolean; text: string } | null>(null);

  let price = $state({ asset: "", eur: "", from: "", to: "", note: "" });
  let savings = $state({ institution: "", name: "", opened: "", amount: "", rate: "", matures: "", closed: "", pays: "maturity", note: "" });
  let rates = $state({ year: "", usc_exempt: "", usc_bands: "", prsi: "", source: "", note: "" });
  let reorg = $state({ date: "", from: "", to: "", qty: "", new_value: "", retained_value: "", cash: "", note: "" });

  function load() {
    get<{ values: Value[] }>("/api/values")
      .then((r) => (values = r.values))
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  async function add(path: string, body: object, reset: () => void) {
    try {
      const v = await post<Value & { reorg?: { cash: { Minor: number } } }>(path, body);
      msg = { ok: true, text: `Added ${v.id}: ${v.summary}${v.reorg && v.reorg.cash.Minor > 0 ? ". The matching cash payment, if any, is queued as sale proceeds on the Review page." : ""}` };
      reset();
      load();
    } catch (e) {
      msg = { ok: false, text: `Not added: ${(e as Error).message}` };
    }
  }

  async function remove(id: string) {
    try {
      await post("/api/values/remove", { id });
      msg = { ok: true, text: `Removed ${id}. It stays listed; reports no longer use it.` };
      load();
    } catch (e) {
      msg = { ok: false, text: (e as Error).message };
    }
  }
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !values}
  <Spinner />
{:else}
  <p class="muted">
    Values no statement holds: a coin's price, to value crypto rewards that came with none, and the market values that settle a merger or spin-off.
    Each one is kept with when you added it, and is named in the report wherever it is used.
  </p>
  {#if msg}<Notice tone={msg.ok ? "success" : "error"} variant="inline" message={msg.text} />{/if}

  <section>
    <h2>Your values</h2>
    {#if values.length}
      <Table ariaLabel="Your values" unsorted>
        {#snippet header()}
          <TableHeaderCell label="ID" />
          <TableHeaderCell label="What" />
          <TableHeaderCell label="Added" />
          <TableHeaderCell label="" />
        {/snippet}
        {#each values as v (v.id)}
          <tr class:muted={v.removed_at}>
            <td>{v.id}</td>
            <td><Chip size="sm" tone="neutral">{({ price: "Price", savings: "Savings account", rates: "Tax rates", reorg: "Merger or spin-off", relief: "Credit or relief", "trade-edit": "Trade correction" } as Record<string, string>)[v.kind] ?? v.kind}</Chip> {v.summary}</td>
            <td class="nowrap">{v.added_at}</td>
            <td>{#if v.removed_at}Removed {v.removed_at}{:else}<Button size="sm" label="Stop using" onclick={() => remove(v.id)} />{/if}</td>
          </tr>
        {/each}
      </Table>
    {:else}
      <EmptyState title="Nothing entered yet" />
    {/if}
  </section>

  <div {@attach focusable("price")}><Disclosure title="Add a price for an old crypto reward" open={param("focus") === "price"}>
    <p class="muted small">Only needed if a reward came with no value. Today's prices come from live prices in Settings. Ranges for one coin may not overlap.</p>
    <div class="grid">
      <label>Coin<TextInput bind:value={price.asset} placeholder="DOT" /></label>
      <label>Price in euro, per coin<TextInput bind:value={price.eur} placeholder="5.53" /></label>
      <label>From (YYYY-MM-DD)<TextInput bind:value={price.from} placeholder="2026-01-01" /></label>
      <label>To (empty: the same day)<TextInput bind:value={price.to} placeholder="2026-01-31" /></label>
      <label class="wide">Where the price came from<TextInput bind:value={price.note} placeholder="Revolut app, monthly average" /></label>
    </div>
    <Button tone="info" surface="solid" label="Add price" onclick={() => add("/api/values/price", price, () => (price = { asset: "", eur: "", from: "", to: "", note: "" }))} />
  </Disclosure></div>

  <div {@attach focusable("savings")}><SettingsSection
    title="Add a savings account"
    description="For a bank that gives no statement export (e.g. Raisin's partner banks). taxfold works out the interest it pays from the amount, rate and dates, as an estimate: check it against the bank's interest certificate."
  >
    <div class="grid">
      <label>Bank<TextInput bind:value={savings.institution} placeholder="Raisin (Example Bank AG)" /></label>
      <label>Account name<TextInput bind:value={savings.name} placeholder="12-month fixed term" /></label>
      <label>Opened (YYYY-MM-DD)<TextInput bind:value={savings.opened} placeholder="2026-01-15" /></label>
      <label>Amount deposited (€)<TextInput bind:value={savings.amount} placeholder="10000" /></label>
      <label>Yearly rate (%)<TextInput bind:value={savings.rate} placeholder="2.75" /></label>
      <label>Interest paid
        <SelectDropdown
          title="Interest paid"
          options={[{ value: "maturity", label: "At maturity" }, { value: "annually", label: "Yearly" }, { value: "quarterly", label: "Quarterly" }, { value: "monthly", label: "Monthly" }]}
          value={savings.pays}
          onchange={(v: string) => (savings.pays = v)}
        />
      </label>
      <label>Matures (fixed term)<TextInput bind:value={savings.matures} placeholder="2027-01-15" /></label>
      <label>Closed (easy access, if closed)<TextInput bind:value={savings.closed} /></label>
      <label>Note<TextInput bind:value={savings.note} placeholder="from the Raisin dashboard" /></label>
    </div>
    <Button
      tone="info"
      surface="solid"
      label="Add savings account"
      onclick={() => add("/api/values/savings", savings, () => (savings = { institution: "", name: "", opened: "", amount: "", rate: "", matures: "", closed: "", pays: "maturity", note: "" }))}
    />
  </SettingsSection></div>

  <div {@attach focusable("reorg")}><SettingsSection
    title="Settle a merger or spin-off"
    description="Your cost is split in proportion to the values below: the new shares keep their share of the cost and your original purchase dates; any cash is a part sale (TCA 1997 s584). For a spin-off you keep the old shares, so give their value too."
  >
    <div class="grid">
      <label>Date (YYYY-MM-DD)<TextInput bind:value={reorg.date} placeholder="2026-11-17" /></label>
      <label>Old shares (ticker)<TextInput bind:value={reorg.from} placeholder="OLDCO" /></label>
      <label>New shares (ticker)<TextInput bind:value={reorg.to} placeholder="NEWCO" /></label>
      <label>Number of new shares received<TextInput bind:value={reorg.qty} /></label>
      <label>Value of the new shares received (€)<TextInput bind:value={reorg.new_value} /></label>
      <label>Value of the old shares you kept (€, spin-offs only)<TextInput bind:value={reorg.retained_value} /></label>
      <label>Cash received (€)<TextInput bind:value={reorg.cash} /></label>
      <label>Where the values came from<TextInput bind:value={reorg.note} placeholder="broker notice" /></label>
    </div>
    <Button
      tone="info"
      surface="solid"
      label="Settle it"
      onclick={() => add("/api/values/reorg", reorg, () => (reorg = { date: "", from: "", to: "", qty: "", new_value: "", retained_value: "", cash: "", note: "" }))}
    />
  </SettingsSection></div>

  <div {@attach focusable("rates")}><SettingsSection
    title="Add a year's USC and PRSI rates"
    description="For a tax year taxfold does not have rates for yet (they are set in each autumn's Budget). Copy them from Revenue's USC page and the Department of Social Protection's PRSI rates, and give the page you used: the report cites it. Entered rates never replace the ones built into taxfold."
  >
    <div class="grid">
      <label>Tax year<TextInput bind:value={rates.year} placeholder="2027" /></label>
      <label>USC: no USC at or below (€)<TextInput bind:value={rates.usc_exempt} placeholder="13000" /></label>
      <label>USC bands (limit in € : rate %, the last with no limit)<TextInput bind:value={rates.usc_bands} placeholder="12012:0.5, 28700:2, 70044:3, :8" /></label>
      <label>PRSI on dividends and interest for the year (%)<TextInput bind:value={rates.prsi} placeholder="4.35" /></label>
      <label>Source page (https)<TextInput bind:value={rates.source} placeholder="https://www.revenue.ie/..." /></label>
      <label>Note<TextInput bind:value={rates.note} /></label>
    </div>
    <Button
      tone="info"
      surface="solid"
      label="Add rates"
      onclick={() => add("/api/values/rates", { ...rates, year: Number(rates.year) || 0 }, () => (rates = { year: "", usc_exempt: "", usc_bands: "", prsi: "", source: "", note: "" }))}
    />
  </SettingsSection></div>
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  h2 {
    font-size: var(--font-size-md);
  }
  .grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
    gap: var(--space-4) var(--space-6);
    margin-bottom: var(--space-5);
  }
  label {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
