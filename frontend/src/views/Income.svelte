<script lang="ts">
  import { focusable } from "../lib/focus";
  import { Button, Notice, SelectDropdown, SettingsSection, Spinner, Table, TableHeaderCell, TextInput, Toggle } from "@kenn-io/kit-ui";
  import { get, post, type SettingsView } from "../lib/api";

  let { years }: { years: number[] } = $props();
  let view = $state<SettingsView | null>(null);
  let error = $state("");
  let msg = $state<{ ok: boolean; text: string } | null>(null);

  let paye = $state(true);
  let rate = $state("");
  let pay = $state("");
  let rewards = $state("");
  let rows = $state<Record<number, { pay: string; rate: string }>>({});

  const rates = [
    { value: "single", label: "Work it out: single" },
    { value: "single_parent", label: "Work it out: single parent" },
    { value: "married_one", label: "Work it out: married, one income" },
    { value: "20", label: "Always 20%" },
    { value: "40", label: "Always 40%" },
  ];
  const listed = $derived([...years].sort((a, b) => b - a));

  function fillUsual(v: SettingsView) {
    view = v;
    paye = v.settings.paye;
    rate = v.settings.rate_band || (v.settings.marginal_rate_bps ? String(v.settings.marginal_rate_bps / 100) : "");
    pay = v.paye_income;
    rewards = v.settings.rewards_income ?? "";
  }
  function fillYear(v: SettingsView, y: number) {
    const s = v.settings.income_years?.[String(y)];
    rows[y] = { pay: s?.paye_income_cents ? String(s.paye_income_cents / 100) : "", rate: s?.rate ?? "" };
  }

  $effect(() => {
    get<SettingsView>("/api/settings")
      .then((v) => {
        for (const y of years) fillYear(v, y);
        fillUsual(v);
      })
      .catch((e: Error) => (error = e.message));
  });

  async function saveUsual() {
    msg = null;
    try {
      // The settings form is saved whole: take the rest as it is now.
      const now = await get<SettingsView>("/api/settings");
      fillUsual(
        await post<SettingsView>("/api/settings", {
          paye,
          marginal: rate,
          paye_income: pay,
          rewards_income: rewards,
          exit_rate: now.exit_rate,
          dirt: Object.fromEntries(now.institutions.map((i) => [i.name, i.value])),
          withholding: Object.fromEntries(now.dividend_insts.map((i) => [i.name, i.value || "unknown"])),
        }),
      );
      msg = { ok: true, text: "Saved." };
    } catch (e) {
      msg = { ok: false, text: `Not saved: ${(e as Error).message}` };
    }
  }

  async function saveYear(y: number, clear = false) {
    msg = null;
    try {
      const v = await post<SettingsView>("/api/income", { year: y, ...(clear ? { pay: "", rate: "" } : rows[y]) });
      view = v;
      fillYear(v, y);
      msg = { ok: true, text: clear ? `${y} is back to your usual.` : `Saved ${y}.` };
    } catch (e) {
      msg = { ok: false, text: `${y} not saved: ${(e as Error).message}` };
    }
  }
  const isSet = (y: number) => !!view?.settings.income_years?.[String(y)];
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !view}
  <Spinner />
{:else}
  {#if msg}<Notice tone={msg.ok ? "success" : "error"} variant="inline" message={msg.text} />{/if}

  <SettingsSection title="Usually" description="Used for every year, unless you say a year was different below.">
    <div class="fields">
      <Toggle bind:checked={paye} label="I'm a PAYE employee or pensioner" />
      <label {@attach focusable("paye-income")}>Gross pay and pensions for a year (€) <span class="muted small">before tax</span>
        <TextInput bind:value={pay} placeholder="55000" />
      </label>
      <label {@attach focusable("marginal")}>Income tax rate <span class="muted small">taxfold can work it out from the pay</span>
        <SelectDropdown title="Income tax rate" options={[{ value: "", label: "Not set" }, ...rates]} value={rate} onchange={(v: string) => (rate = v)} />
      </label>
      <label {@attach focusable("rewards")}>Count crypto staking rewards as income <span class="muted small">Revenue's guidance does not say; at their value when received</span>
        <SelectDropdown title="Rewards as income" options={[{ value: "", label: "Not decided" }, { value: "yes", label: "Yes" }, { value: "no", label: "No" }]} value={rewards} onchange={(v: string) => (rewards = v)} />
      </label>
    </div>
    <div class="save"><Button tone="info" surface="solid" label="Save" onclick={saveUsual} /></div>
  </SettingsSection>

  <SettingsSection title="If a year was different" description="A new job, a raise, or only part of the year worked. Fill in what was different and leave the rest.">
    <Table unsorted ariaLabel="Income by tax year">
      {#snippet header()}
        <TableHeaderCell label="Tax year" />
        <TableHeaderCell label="Gross pay and pensions (€)" />
        <TableHeaderCell label="Income tax rate" />
        <TableHeaderCell label="" />
      {/snippet}
      {#each listed as y (y)}
        {#if rows[y]}
          <tr data-year={y}>
            <td>{y}</td>
            <td><TextInput bind:value={rows[y]!.pay} placeholder={pay ? `usual: ${pay}` : "not set"} ariaLabel={`Pay in ${y}`} /></td>
            <td><SelectDropdown title={`Income tax rate in ${y}`} options={[{ value: "", label: "Same as usual" }, ...rates]} value={rows[y]!.rate} onchange={(v: string) => (rows[y]!.rate = v)} /></td>
            <td class="actions">
              <Button size="sm" tone="info" surface="solid" label="Save" onclick={() => saveYear(y)} />
              {#if isSet(y)}<Button size="sm" label="Back to usual" onclick={() => saveYear(y, true)} />{/if}
            </td>
          </tr>
        {/if}
      {/each}
    </Table>
  </SettingsSection>
{/if}

<style>
  .fields {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
    gap: var(--space-5);
    align-items: end;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .save {
    margin-top: var(--space-4);
  }
  .actions {
    display: flex;
    gap: var(--space-3);
  }
</style>
