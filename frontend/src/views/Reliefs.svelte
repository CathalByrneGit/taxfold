<script lang="ts">
  import Glossed from "../components/Glossed.svelte";
  import { Button, Chip, EmptyState, MetricCard, Notice, SelectDropdown, SettingsSection, Spinner, Table, TableHeaderCell, TextInput, Toggle } from "@kenn-io/kit-ui";
  import { get, money, post, ruleValue, upload, type Reliefs } from "../lib/api";

  let { year }: { year: number } = $props();
  let rv = $state<Reliefs | null>(null);
  let error = $state("");
  let msg = $state<{ ok: boolean; text: string } | null>(null);

  const labels: Record<string, string> = {
    health: "Health expenses",
    rent: "Rent tax credit",
    remote: "Remote working",
    tuition: "Tuition fees",
    flat_rate: "Flat-rate expenses",
    pension: "Pension contributions",
  };
  const blank = () => ({
    kind: "health",
    description: "",
    amount: "",
    refund: "",
    dental: false,
    joint: false,
    heat_elec: "",
    broadband: "",
    days: "",
    allowance: "",
    part_time: false,
    age: "",
    earnings: "",
  });
  let form = $state(blank());
  let receipts = $state<FileList | null>(null);

  function load() {
    if (!year) return;
    get<Reliefs>(`/api/reliefs?year=${year}`)
      .then((r) => (rv = r))
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  async function add() {
    const claim = { ...form, year, days: Number(form.days) || 0, age: Number(form.age) || 0 };
    const fd = new FormData();
    fd.append("claim", JSON.stringify(claim));
    for (const f of receipts ?? []) fd.append("receipts", f);
    try {
      const v = await upload<{ id: string; summary: string }>("/api/reliefs", fd);
      msg = { ok: true, text: `Added ${v.id}: ${v.summary}` };
      form = { ...blank(), kind: form.kind };
      receipts = null;
      load();
    } catch (e) {
      msg = { ok: false, text: `Not added: ${(e as Error).message}` };
    }
  }

  async function remove(id: string) {
    try {
      await post("/api/values/remove", { id });
      msg = { ok: true, text: `Removed ${id}. It stays listed on the Values page; this page no longer counts it.` };
      load();
    } catch (e) {
      msg = { ok: false, text: (e as Error).message };
    }
  }
</script>

{#if error}
  <Notice tone="error" title="Credits and reliefs could not be worked out" message={error} />
{:else if !rv}
  <Spinner />
{:else}
  <section>
    <p class="muted">
      Tax credits and reliefs you claim on Form 12 (or Form 11): what you paid, what the rules allow, and roughly how much tax each saves.
      Claims for {rv.year} can be made until {rv.claim_by}. Receipts you add are kept with the claim and go in the evidence pack.
    </p>
    {#if rv.expired}<Notice tone="warning" variant="inline" message={`The four-year time limit for ${rv.year} has passed: Revenue will not refund tax for it.`} />{/if}
    {#each rv.flags as f (f.id)}<Notice tone="warning" variant="inline"><div><Glossed text={f.message} /></div></Notice>{/each}
    {#if msg}<Notice tone={msg.ok ? "success" : "error"} variant="inline" message={msg.text} />{/if}
  </section>

  {#if rv.lines.length}
    <div class="metrics">
      <MetricCard label="Estimated tax saved" value={money(rv.total)} />
      <MetricCard label="Claim by" value={rv.claim_by} />
    </div>
    <section>
      <Table ariaLabel="Credits and reliefs" unsorted>
        {#snippet header()}
          <TableHeaderCell label="Claim" />
          <TableHeaderCell label="Paid" numeric />
          <TableHeaderCell label="Allowed" numeric />
          <TableHeaderCell label="Saves about" numeric />
          <TableHeaderCell label="Where it goes" />
        {/snippet}
        {#each rv.lines as l (l.kind)}
          <tr>
            <td>
              <div><strong><Glossed text={l.label} /></strong></div>
              {#each l.detail as d (d)}<div class="muted small"><Glossed text={d} /></div>{/each}
            </td>
            <td class="num nowrap">{money(l.claimed)}</td>
            <td class="num nowrap">{money(l.allowed)}</td>
            <td class="num nowrap">{money(l.saving)}</td>
            <td class="small">Form 12: {l.form12}<br />Form 11: line {l.form11}</td>
          </tr>
        {/each}
      </Table>
    </section>
  {/if}

  <section>
    <h2>Your claims for {rv.year}</h2>
    {#if rv.claims.length}
      <Table ariaLabel="Your claims" unsorted>
        {#snippet header()}
          <TableHeaderCell label="ID" />
          <TableHeaderCell label="What" />
          <TableHeaderCell label="Receipts" />
          <TableHeaderCell label="" />
        {/snippet}
        {#each rv.claims as c (c.id)}
          <tr>
            <td>{c.id}</td>
            <td><Chip size="sm" tone="neutral">{labels[c.kind] ?? c.kind}</Chip> {c.description || ""} {c.amount ? `€${c.amount}` : ""}</td>
            <td class="small">{#each c.receipts as r (r.sha256)}<div>{r.name}</div>{:else}<span class="muted">none</span>{/each}</td>
            <td><Button size="sm" label="Stop using" onclick={() => remove(c.id)} /></td>
          </tr>
        {/each}
      </Table>
    {:else}
      <EmptyState title={`No claims entered for ${rv.year}`} />
    {/if}
  </section>

  <SettingsSection title={`Add a claim for ${rv.year}`} description="Enter totals for the year. Change the tax year at the top to claim for an earlier year still open.">
    <div class="grid">
      <label>What
        <SelectDropdown title="What" options={rv.kinds.map((k) => ({ value: k, label: labels[k] ?? k }))} value={form.kind} onchange={(v: string) => (form.kind = v)} />
      </label>
      <label>Description<TextInput bind:value={form.description} placeholder={form.kind === "tuition" ? "MSc fees 2026/27" : "GP visits"} /></label>
      {#if form.kind === "remote"}
        <label>Heat and electricity bills for the year (€)<TextInput bind:value={form.heat_elec} placeholder="1500" /></label>
        <label>Broadband bills for the year (€)<TextInput bind:value={form.broadband} placeholder="600" /></label>
        <label>Days worked from home<TextInput bind:value={form.days} placeholder="120" /></label>
        <label>Paid by your employer tax-free (€)<TextInput bind:value={form.allowance} placeholder="0" /></label>
      {:else}
        <label>
          {({ health: "Paid in the year (€)", rent: "Rent paid in the year (€)", tuition: "Fees for the course (€)", flat_rate: "Flat-rate expense for your job (€)", pension: "Contributions not relieved through payroll (€)" } as Record<string, string>)[form.kind]}
          <TextInput bind:value={form.amount} />
        </label>
      {/if}
      {#if form.kind === "health"}
        <label>Paid back by insurance or the HSE (€)<TextInput bind:value={form.refund} placeholder="0" /></label>
        <div class="toggle"><Toggle bind:checked={form.dental} label="Non-routine dental (Form Med 2)" /></div>
      {/if}
      {#if form.kind === "rent"}
        <div class="toggle"><Toggle bind:checked={form.joint} label="Jointly assessed with a spouse or civil partner" /></div>
      {/if}
      {#if form.kind === "tuition"}
        <div class="toggle"><Toggle bind:checked={form.part_time} label="Part-time course" /></div>
      {/if}
      {#if form.kind === "pension"}
        <label>Your age on 31 December<TextInput bind:value={form.age} placeholder="42" /></label>
        <label>Net relevant earnings (€)<TextInput bind:value={form.earnings} placeholder="60000" /></label>
      {/if}
      <label class="file">Receipts (kept with the claim)<input type="file" multiple bind:files={receipts} /></label>
    </div>
    <Button tone="info" surface="solid" label="Add claim" onclick={add} />
  </SettingsSection>
  {#if rv.lines.length}
    <section>
      <h2>Rates and limits used</h2>
      <ul class="small">
        {#each rv.rules.filter((r) => rv?.lines.some((l) => l.rules.includes(r.id))) as r (r.id)}
          <li>{r.label}: {ruleValue(r)} (<a href={r.source} target="_blank" rel="noreferrer">source</a>)</li>
        {/each}
      </ul>
    </section>
  {/if}
  <p class="muted small">{rv.notice}</p>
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
  .metrics {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(200px, 1fr));
    gap: var(--space-4);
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
  .toggle {
    display: flex;
    align-items: flex-end;
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
