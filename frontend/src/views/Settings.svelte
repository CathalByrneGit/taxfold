<script lang="ts">
  import { focusable } from "../lib/focus";
  import { Button, Disclosure, Notice, SelectDropdown, SettingsSection, Spinner, TextInput, Toggle } from "@kenn-io/kit-ui";
  import { today } from "../lib/demo";
  import { download, get, post, upload, type FXStatus, type LivePrices, type ModelStatus, type SettingsView, type SharePrices } from "../lib/api";

  let view = $state<SettingsView | null>(null);
  let error = $state("");
  let msg = $state<{ ok: boolean; text: string } | null>(null);

  // The main form, as text fields (saved together).
  let exitRate = $state("");
  let dirt = $state<Record<string, string>>({});
  let wht = $state<Record<string, string>>({});

  let model = $state({ enabled: false, provider: "openai", endpoint: "", name: "", key_env: "", sort_name: "", read_name: "", text_name: "" });
  let ratesFile = $state<FileList | null>(null);
  let fxBusy = $state(false);
  // Later answers to "was tax taken abroad?", by first tax year.
  let newFrom = $state<Record<string, { year: string; value: string }>>({});
  const whtOptions = $derived([{ value: "unknown", label: "Not sure" }, ...(view?.treaty_countries ?? []).map((c) => ({ value: c, label: `Yes: ${c} tax at the treaty rate` })), { value: "none", label: "No, paid in full" }]);
  const yearChoices = Array.from({ length: today().getFullYear() - 2014 }, (_, i) => String(today().getFullYear() + 1 - i)).map((y) => ({ value: y, label: y }));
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
    exitRate = v.exit_rate;
    dirt = Object.fromEntries(v.institutions.map((i) => [i.name, i.value]));
    wht = Object.fromEntries(v.dividend_insts.map((i) => [i.name, i.value || "unknown"]));
    const m = v.model;
    model = { enabled: m.enabled, provider: "openai", endpoint: m.endpoint ?? "", name: m.name ?? "", key_env: m.key_env ?? "", sort_name: m.sort_name ?? "", read_name: m.read_name ?? "", text_name: m.text_name ?? "" };
  }

  $effect(() => {
    get<SettingsView>("/api/settings")
      .then(fill)
      .catch((e: Error) => (error = e.message));
  });

  async function save() {
    try {
      // Pay and tax rate belong to the Income page: send them back as they are now.
      fill(await get<SettingsView>("/api/settings").then((now) => post<SettingsView>("/api/settings", { paye: now.settings.paye, marginal: now.settings.rate_band || (now.settings.marginal_rate_bps ? String(now.settings.marginal_rate_bps / 100) : ""), paye_income: now.paye_income, rewards_income: now.settings.rewards_income ?? "", exit_rate: exitRate, dirt, withholding: wht })));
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

  <SettingsSection title="Funds and ETFs" description="Your pay and tax rate are on the Income page.">
    <div class="fields">
      <label>Exit tax rate override (%) <span class="muted small">leave empty to use the rate in law for each year</span>
        <TextInput bind:value={exitRate} placeholder="rate in law" />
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
              <div><Button size="sm" label="This changed in a later year" onclick={() => (newFrom[inst.name] = { year: String(today().getFullYear()), value: "US" })} /></div>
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

  <SettingsSection title="AI" description="Optional, and only ever models running on this computer. They suggest and answer; nothing in your records changes until you approve it.">
    <div class="ai-head">
      <Toggle bind:checked={model.enabled} label="Use AI" />
      {#if !view.model.enabled}
        <span class="muted small">Off. taxfold sends nothing to any model.</span>
      {:else if view.model.blocked}
        <span class="small">On, but not working yet: {view.model.blocked}</span>
      {:else}
        <span class="muted small">On, on this computer.</span>
      {/if}
    </div>
    <div class="models">
      <div class="card">
        <h3>Ask and answer</h3>
        <p class="muted small">The Ask button, and help setting up a new bank's file. A general model, such as Gemma.</p>
        {#if view.model.llama_models.length > 0}
          <SelectDropdown title="Model for asking" options={[{ value: "", label: "Choose a model" }, ...view.model.llama_models.map((n) => ({ value: n, label: n }))]} value={view.model.llama_models.includes(model.name) ? model.name : ""} onchange={(v: string) => { if (v) { model.name = v; model.endpoint = ""; model.key_env = ""; } }} />
        {:else}
          <p class="small">No models found. Install llama.cpp and download one, or point to your own server below.</p>
        {/if}
      </div>
      <div class="card">
        <h3>Sorting payments</h3>
        <p class="muted small">Suggests what the payments on the Review page are, and leaves the ones it can't tell. A decision model, such as Kev-4B.</p>
        {#if view.model.decision_models.length > 0}
          <SelectDropdown title="Model for sorting payments" options={[{ value: "", label: "Use the Ask model" }, ...view.model.decision_models.map((n) => ({ value: n, label: n }))]} value={model.sort_name} onchange={(v: string) => (model.sort_name = v)} />
        {:else}
          <p class="small">Uses the Ask model. To use a decision model, save its .gguf file in ~/models/decision.</p>
        {/if}
      </div>
      <div class="card">
        <h3>Reading PDFs</h3>
        <p class="muted small">Pulls the rows out of statement pages that taxfold has no reader for.</p>
        <span class="small">PDFs with text in them</span>
        <SelectDropdown title="Reader for PDFs with text" options={[{ value: "", label: "Use the Ask model" }, { value: "pleias", label: "Pleias-OCR" }]} value={model.text_name} onchange={(v: string) => (model.text_name = v)} />
        <span class="small">Scans and photos</span>
        {#if view.model.pdf_reader || model.read_name}
          <SelectDropdown title="Model for reading PDFs" options={[{ value: "", label: "Use the Ask model" }, { value: "pleias", label: "Pleias-OCR" }]} value={model.read_name} onchange={(v: string) => (model.read_name = v)} />
        {:else}
          <p class="small">Uses the Ask model. For a much faster reader of scans, see "Reading scanned statements" in the README.</p>
        {/if}
      </div>
    </div>
    <Disclosure title="Use your own server (LM Studio, Unsloth Studio)">
      <div class="fields advanced">
        <label>Address <span class="muted small">on this computer; leave empty to let taxfold start llama.cpp</span><TextInput bind:value={model.endpoint} placeholder="http://127.0.0.1:8080" /></label>
        <label>Model name <span class="muted small">as your server calls it</span><TextInput bind:value={model.name} placeholder="qwen3-4b" /></label>
        <label>API key variable <span class="muted small">if your server wants a key: the name of an environment variable</span><TextInput bind:value={model.key_env} placeholder="MODEL_API_KEY" /></label>
      </div>
    </Disclosure>
    <div><Button tone="info" surface="solid" label="Save" onclick={saveModel} /></div>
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
  .ai-head {
    display: flex;
    gap: var(--space-5);
    align-items: center;
  }
  .models {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(260px, 1fr));
    gap: var(--space-4);
  }
  .card {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    padding: var(--space-5);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
  }
  .card h3 {
    font-size: var(--font-size-sm);
    margin: 0;
  }
  .card p {
    margin: 0;
  }
  .card p.muted {
    flex: 1;
  }
  .advanced {
    margin-top: var(--space-4);
    align-items: start;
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
