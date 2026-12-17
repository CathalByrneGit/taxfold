<script lang="ts">
  import { focusable } from "../lib/focus";
  import { Button, Notice, SelectDropdown, SettingsSection, Spinner, TextInput, Toggle } from "@kenn-io/kit-ui";
  import { download, get, post, ruleValue, upload, type FXStatus, type LivePrices, type ModelStatus, type SettingsView, type SharePrices } from "../lib/api";

  let view = $state<SettingsView | null>(null);
  let error = $state("");
  let msg = $state<{ ok: boolean; text: string } | null>(null);

  // The main form, as text fields (saved together).
  let paye = $state(true);
  let marginal = $state("");
  let payeIncome = $state("");
  let rewards = $state("");
  let exitRate = $state("");
  let dirt = $state<Record<string, string>>({});
  let wht = $state<Record<string, string>>({});

  let model = $state({ enabled: false, provider: "ollama", endpoint: "", name: "", cloud_provider: "", key_env: "" });
  let ratesFile = $state<FileList | null>(null);
  let fxBusy = $state(false);
  // Later answers to "was tax taken abroad?", by first tax year.
  let newFrom = $state<Record<string, { year: string; value: string }>>({});
  const whtOptions = $derived([{ value: "unknown", label: "Not sure" }, ...(view?.treaty_countries ?? []).map((c) => ({ value: c, label: `Yes: ${c} tax at the treaty rate` })), { value: "none", label: "No, paid in full" }]);
  const yearChoices = Array.from({ length: new Date().getFullYear() - 2014 }, (_, i) => String(new Date().getFullYear() + 1 - i)).map((y) => ({ value: y, label: y }));
  async function setFrom(institution: string, year: number, value: string) {
    msg = null;
    try {
      const from = await post<Record<string, string> | null>("/api/settings/withholding-from", { institution, year, value });
      const inst = view?.dividend_insts.find((i) => i.name === institution);
      if (inst) inst.from = from ?? undefined;
      delete newFrom[institution];
    } catch (e) {
      msg = { ok: false, text: (e as Error).message };
    }
  }
  let live = $state<LivePrices | null>(null);
  let liveError = $state("");
  get<LivePrices>("/api/prices")
    .then((p) => (live = p))
    .catch((e: Error) => (liveError = e.message));
  async function toggleLive() {
    if (!live) return;
    liveError = "";
    try {
      live = await post<LivePrices>("/api/prices", { enabled: !live.enabled });
    } catch (e) {
      liveError = (e as Error).message;
    }
  }

  let shares = $state<SharePrices | null>(null);
  get<SharePrices>("/api/prices/shares")
    .then((p) => (shares = p))
    .catch((e: Error) => (liveError = e.message));
  async function toggleShares() {
    if (!shares) return;
    liveError = "";
    try {
      shares = await post<SharePrices>("/api/prices/shares", { enabled: !shares.enabled });
    } catch (e) {
      liveError = (e as Error).message;
    }
  }

  function fill(v: SettingsView) {
    view = v;
    paye = v.settings.paye;
    marginal = v.settings.rate_band || (v.settings.marginal_rate_bps ? String(v.settings.marginal_rate_bps / 100) : "");
    payeIncome = v.paye_income;
    rewards = v.settings.rewards_income ?? "";
    exitRate = v.exit_rate;
    dirt = Object.fromEntries(v.institutions.map((i) => [i.name, i.value]));
    wht = Object.fromEntries(v.dividend_insts.map((i) => [i.name, i.value || "unknown"]));
    const m = v.model;
    model = { enabled: m.enabled, provider: m.provider || "ollama", endpoint: m.endpoint ?? "", name: m.name ?? "", cloud_provider: m.cloud_provider ?? "", key_env: m.key_env ?? "" };
  }

  $effect(() => {
    get<SettingsView>("/api/settings")
      .then(fill)
      .catch((e: Error) => (error = e.message));
  });

  async function save() {
    try {
      fill(await post<SettingsView>("/api/settings", { paye, marginal, paye_income: payeIncome, rewards_income: rewards, exit_rate: exitRate, dirt, withholding: wht }));
      msg = { ok: true, text: "Saved." };
    } catch (e) {
      msg = { ok: false, text: `Not saved: ${(e as Error).message}` };
    }
  }

  let backupPass = $state("");
  let backupBusy = $state(false);
  async function makeBackup() {
    backupBusy = true;
    try {
      await download("/api/backup", { passphrase: backupPass }, "taxfold-backup.tfbak");
      backupPass = "";
      msg = { ok: true, text: "Backup saved. Keep the passphrase safe: without it the backup cannot be opened." };
    } catch (e) {
      msg = { ok: false, text: `No backup: ${(e as Error).message}` };
    } finally {
      backupBusy = false;
    }
  }

  async function saveModel() {
    try {
      const st = await post<ModelStatus>("/api/settings/model", model);
      if (view) view.model = st;
      msg = { ok: true, text: "Saved model settings." };
    } catch (e) {
      msg = { ok: false, text: `Not saved: ${(e as Error).message}` };
    }
  }

  async function updateRates() {
    fxBusy = true;
    const form = new FormData();
    if (ratesFile?.[0]) form.append("rates", ratesFile[0]);
    try {
      const st = await upload<FXStatus>("/api/settings/fx", form);
      if (view) view.fx = st;
      msg = { ok: true, text: "Exchange rates updated." };
    } catch (e) {
      msg = { ok: false, text: `Exchange rates not updated: ${(e as Error).message}` };
    } finally {
      fxBusy = false;
    }
  }

  const tri = [
    { value: "unknown", label: "Not sure" },
    { value: "yes", label: "Yes, deducted" },
    { value: "no", label: "No, I declare it" },
  ];
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !view}
  <Spinner />
{:else}
  {#if msg}<Notice tone={msg.ok ? "success" : "error"} variant="inline" message={msg.text} />{/if}

  <SettingsSection title="About you">
    <div class="fields">
      <Toggle bind:checked={paye} label="I'm a PAYE employee or pensioner" />
      <label {@attach focusable("marginal")}>Income tax rate <span class="muted small">taxfold can work it out from your gross pay</span>
        <SelectDropdown title="Income tax rate" options={[{ value: "", label: "Not set" }, { value: "single", label: "Work it out: single" }, { value: "single_parent", label: "Work it out: single parent" }, { value: "married_one", label: "Work it out: married, one income" }, { value: "20", label: "Always 20%" }, { value: "40", label: "Always 40%" }]} value={marginal} onchange={(v: string) => (marginal = v)} />
      </label>
      <label {@attach focusable("paye-income")}>Gross pay and pensions this year (€) <span class="muted small">before tax; puts USC on dividends in the right band</span>
        <TextInput bind:value={payeIncome} placeholder="55000" />
      </label>
      <label {@attach focusable("rewards")}>Count crypto staking rewards as income <span class="muted small">Revenue's guidance does not say; at their value when received</span>
        <SelectDropdown title="Rewards as income" options={[{ value: "", label: "Not decided" }, { value: "yes", label: "Yes" }, { value: "no", label: "No" }]} value={rewards} onchange={(v: string) => (rewards = v)} />
      </label>
      <label>Exit tax rate override (%) <span class="muted small">empty: the rate in law ({view.law_rates.map((r) => `${ruleValue(r)} ${r.label}`).join(", ")})</span>
        <TextInput bind:value={exitRate} placeholder="law" />
      </label>
    </div>
  </SettingsSection>

  {#if view.institutions.length}
    <div {@attach focusable("dirt")}><SettingsSection title="Does each institution deduct DIRT from your interest?" description="Irish banks normally deduct DIRT. If you're not sure, taxfold treats interest as untaxed so the estimate errs on the safe side.">
      <div class="fields">
        {#each view.institutions as inst (inst.name)}
          <label>{inst.name}{#if inst.assume_dirt} <span class="muted small">(Irish bank: assumed deducted if not sure)</span>{/if}
            <SelectDropdown title={`DIRT at ${inst.name}`} options={tri} value={dirt[inst.name] ?? "unknown"} onchange={(v: string) => (dirt[inst.name] = v)} />
          </label>
        {/each}
      </div>
    </SettingsSection></div>
  {/if}

  {#if view.dividend_insts.length}
    <div {@attach focusable("wht")}><SettingsSection title="Foreign dividends: was tax taken abroad?" description="US companies usually withhold 15% when you have given your broker a W-8BEN form. Ireland taxes the full dividend and gives you a credit for that 15%. If you're not sure, taxfold counts the amount received and gives no credit.">
      <div class="fields">
        {#each view.dividend_insts as inst (inst.name)}
          {@const changes = Object.entries(inst.from ?? {}).sort(([x], [y]) => Number(x) - Number(y))}
          {@const draft = newFrom[inst.name]}
          <div class="wht">
            <label>{inst.name}{#if changes.length} <span class="muted small">until the end of {Number(changes[0]![0]) - 1}</span>{/if}
              <SelectDropdown
                title={`Foreign tax on ${inst.name} dividends`}
                options={whtOptions}
                value={wht[inst.name] ?? "unknown"}
                onchange={(v: string) => (wht[inst.name] = v)}
              />
            </label>
            {#each changes as [from, value], i (from)}
              <label>
                <span class="muted small">{changes[i + 1] ? `from ${from} to ${Number(changes[i + 1]![0]) - 1}` : `from ${from} to now`}</span>
                <SelectDropdown title={`Foreign tax on ${inst.name} dividends from ${from}`} options={whtOptions} {value} onchange={(v: string) => setFrom(inst.name, Number(from), v)} />
              </label>
              <div><Button size="sm" label="Remove" onclick={() => setFrom(inst.name, Number(from), "")} /></div>
            {/each}
            {#if draft}
              <label><span class="muted small">From the start of</span>
                <SelectDropdown title="From year" options={yearChoices} value={draft.year} onchange={(v: string) => (draft.year = v)} />
              </label>
              <label><span class="muted small">the answer is</span>
                <SelectDropdown title="Answer from that year" options={whtOptions} value={draft.value} onchange={(v: string) => (draft.value = v)} />
              </label>
              <div class="row">
                <Button size="sm" tone="info" surface="solid" label="Add" onclick={() => setFrom(inst.name, Number(draft.year), draft.value)} />
                <Button size="sm" label="Cancel" onclick={() => delete newFrom[inst.name]} />
              </div>
            {:else}
              <div><Button size="sm" label="This changed in a later year" onclick={() => (newFrom[inst.name] = { year: String(new Date().getFullYear()), value: "US" })} /></div>
            {/if}
          </div>
        {/each}
      </div>
    </SettingsSection></div>
  {/if}
  <div><Button tone="info" surface="solid" label="Save" onclick={save} /></div>

  <div {@attach focusable("fx")}><SettingsSection title="Exchange rates" description="For trades and payments not in euro: each is converted at the ECB reference rate for its date, or the last day before it with a rate.">
    {#if view.fx.loaded}
      <Notice tone="success" variant="inline" message={`ECB reference rates ${view.fx.first} to ${view.fx.last}, from ${view.fx.source} (${view.fx.fetched}). File SHA-256 ${view.fx.sha256}.`} />
    {:else}
      <Notice tone="info" variant="inline" message="No exchange rates yet. taxfold only contacts the ECB when you press the button below." />
    {/if}
    <p class="small muted">
      {view.fx.non_eur_trades} trade(s) and {view.fx.non_eur_payments} payment(s) are not in euro{#if view.fx.missing_rates || view.fx.missing_payment_rates}; {view.fx.missing_rates} trade(s) and {view.fx.missing_payment_rates} payment(s) have no rate and are left out of the figures{/if}.
    </p>
    <div class="row">
      <label class="file">Or use a file you downloaded (eurofxref-hist.zip, or an ECB Data Portal CSV)<input type="file" accept=".zip,.csv" bind:files={ratesFile} /></label>
      <Button tone="info" surface="solid" busy={fxBusy} label={ratesFile?.length ? "Use this file" : view.fx.loaded ? "Update rates from the ECB" : "Fetch rates from the ECB"} onclick={updateRates} />
    </div>
    <p class="small muted">Fetches {view.fx.url}. With a file chosen, that file is used instead and nothing is fetched.</p>
  </SettingsSection></div>

  {#if live}
    <SettingsSection title="Live crypto prices" description="Show what your crypto is worth now on the Plan page. Off unless you turn it on.">
      <Notice tone={live.enabled ? "success" : "info"} variant="inline" message={live.enabled ? "On. Prices are fetched only when you press Refresh on the Plan page." : "Off. taxfold does not contact Kraken."} />
      <p class="small muted">Refreshing downloads all of Kraken's public euro prices, so Kraken sees your IP address but not which coins you hold. Live prices are never used in tax figures.</p>
      <div><Button tone="info" surface="solid" label={live.enabled ? "Turn off" : "Turn on"} onclick={toggleLive} /></div>
      {#if liveError}<Notice tone="error" variant="inline" message={liveError} />{/if}
    </SettingsSection>
  {/if}

  {#if shares}
    <SettingsSection title="Live share prices" description="Show what your shares are worth now on the Plan page. Off unless you turn it on.">
      <Notice tone={shares.enabled ? "success" : "info"} variant="inline" message={shares.enabled ? "On. Prices are fetched only when you press Refresh on the Plan page." : "Off. taxfold does not contact Yahoo Finance. You can still type prices in on the Plan page."} />
      <p class="small muted">Refreshing asks Yahoo Finance for the price of each share you hold, so unlike crypto prices, Yahoo sees which shares those are (not how many) and your IP address. Share prices are never used in tax figures.</p>
      <div><Button tone="info" surface="solid" label={shares.enabled ? "Turn off" : "Turn on"} onclick={toggleShares} /></div>
    </SettingsSection>
  {/if}

  <SettingsSection title="Backup" description="An encrypted copy of everything in this profile: your imported files, records, changes, values and settings. It never leaves this computer unless you move it.">
    <div class="row">
      <label>Passphrase <span class="muted small">at least 12 characters; there is no way to recover it</span>
        <TextInput type="password" bind:value={backupPass} placeholder="a long phrase you will remember" />
      </label>
      <Button tone="info" surface="solid" busy={backupBusy} disabled={backupPass.length < 12} label="Download encrypted backup" onclick={makeBackup} />
    </div>
    <p class="small muted">To restore, use <code>taxfold restore FILE --dir NEW-FOLDER</code>: it makes a new profile and never overwrites one.</p>
  </SettingsSection>

  <SettingsSection title="Model suggestions" description="Optional; off unless you turn it on. A model only ever proposes: suggestions are queued for you to review, never applied.">
    {#if !view.model.enabled}
      <Notice tone="success" variant="inline" message="Off. taxfold sends nothing to any model." />
    {:else if view.model.blocked}
      <Notice tone="warning" variant="inline" message={`On, but blocked: ${view.model.blocked}`} />
    {:else if view.model.local}
      <Notice tone="success" variant="inline" message={`On: ${view.model.name} at ${view.model.resolved_endpoint}, on this computer.`} />
    {:else}
      <Notice tone="warning" variant="inline" message={`On: ${view.model.name} at ${view.model.resolved_endpoint} (${view.model.cloud_provider}), not this computer.`} />
    {/if}
    <div class="fields">
      <Toggle bind:checked={model.enabled} label="Allow model suggestions" />
      <label>Provider
        <SelectDropdown title="Provider" options={[{ value: "ollama", label: "Ollama" }, { value: "openai", label: "OpenAI-compatible server" }]} value={model.provider} onchange={(v: string) => (model.provider = v)} />
      </label>
      <label>Endpoint <span class="muted small">empty: the provider's address on this computer</span><TextInput bind:value={model.endpoint} placeholder="http://127.0.0.1:11434" /></label>
      <label>Model name<TextInput bind:value={model.name} placeholder="llama3.1:8b" /></label>
      <label>Cloud provider <span class="muted small">only to allow a model not on this computer; names where your data goes</span><TextInput bind:value={model.cloud_provider} /></label>
      <label>API key variable <span class="muted small">the name of an environment variable, never the key</span><TextInput bind:value={model.key_env} placeholder="MODEL_API_KEY" /></label>
    </div>
    <div><Button tone="info" surface="solid" label="Save model settings" onclick={saveModel} /></div>
  </SettingsSection>
{/if}

<style>
  .wht {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    align-items: stretch;
  }
  .fields {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: var(--space-5) var(--space-6);
    align-items: end;
  }
  label {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .row {
    display: flex;
    gap: var(--space-5);
    align-items: end;
    flex-wrap: wrap;
  }
  .file {
    font-size: var(--font-size-sm);
  }
</style>
