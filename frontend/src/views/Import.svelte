<script lang="ts">
  import { TextInput, Button, Chip, Notice, SelectDropdown, Spinner, Table, TableHeaderCell } from "@kenn-io/kit-ui";
  import PromptPreview from "../components/PromptPreview.svelte";
  import FileViewer from "../components/FileViewer.svelte";
  import { get, money, post, upload, type Extraction, type ImportInfo, type ImportResult, type WithError } from "../lib/api";

  let { onimported }: { onimported: () => void } = $props();

  let info = $state<ImportInfo | null>(null);
  let error = $state("");
  let opened = $state<string | null>(null);
  let files = $state<FileList | null>(null);
  let profile = $state("");
  let results = $state<ImportResult[]>([]);
  let busy = $state(false);

  let pdf = $state<FileList | null>(null);
  let scan = $state<Extraction | null>(null);
  let scanError = $state("");
  let scanMsg = $state("");
  let scanPages = $state("");

  function load() {
    get<ImportInfo>("/api/import")
      .then((i) => (info = i))
      .catch((e: Error) => (error = e.message));
  }
  $effect(load);

  async function importFiles() {
    if (!files?.length) return;
    busy = true;
    const form = new FormData();
    for (const f of Array.from(files)) form.append("files", f);
    form.append("profile", profile);
    try {
      results = (await upload<{ results: ImportResult[] }>("/api/import", form)).results;
      onimported();
      load();
    } catch (e) {
      results = [{ file: "", ok: false, duplicate: false, records: 0, trades: 0, verified: false, warnings: [], message: (e as Error).message }];
    } finally {
      busy = false;
    }
  }

  async function readScan(action: "preview" | "send") {
    const f = pdf?.[0];
    if (!f) return;
    busy = true;
    scanError = "";
    scanMsg = "";
    const form = new FormData();
    form.append("pdf", f);
    form.append("action", action);
    form.append("pages", scanPages);
    try {
      const r = await upload<WithError<Extraction>>("/api/import/scan", form);
      scan = r.result;
      scanError = r.error ?? "";
    } catch (e) {
      scanError = (e as Error).message;
    } finally {
      busy = false;
    }
  }

  async function importScan() {
    if (!scan?.csv) return;
    try {
      const r = await post<ImportResult>("/api/import/scan/rows", { name: scan.csv_name, csv: scan.csv });
      scanMsg = `${r.file}: ${r.message}`;
      onimported();
      load();
    } catch (e) {
      scanError = (e as Error).message;
    }
  }

  function downloadScan() {
    if (!scan?.csv) return;
    const url = URL.createObjectURL(new Blob([scan.csv], { type: "text/csv" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = scan.csv_name ?? "statement.extracted.csv";
    a.click();
    URL.revokeObjectURL(url);
  }

  const profileOptions = $derived([
    { value: "", label: "Detect automatically" },
    ...(info?.profiles ?? []).map((p) => ({ value: p.name, label: `${p.name} (${p.institution})` })),
  ]);
</script>

{#if error}
  <Notice tone="error" message={error} />
{:else if !info}
  <Spinner />
{:else}
  <section>
    <h2>Import statements</h2>
    <div class="row">
      <label class="file">
        <span>Statement files (CSV, Excel .xlsx, or a Bank of Ireland PDF)</span>
        <input type="file" multiple accept=".csv,.xlsx,.pdf" bind:files />
      </label>
      <SelectDropdown title="Format" options={profileOptions} value={profile} onchange={(v: string) => (profile = v)} />
      <Button tone="info" surface="solid" label="Import" busy={busy} disabled={!files?.length} onclick={importFiles} />
    </div>
    <p class="muted small">Files stay on this computer. Importing the same file twice changes nothing.</p>
    {#if __DEMO__}
      <p class="muted small">
        Files you open here stay in this browser tab. No file of your own to hand?
        <a href="./sample-bunq.csv" download="sample-bunq.csv">Download a sample bunq export.</a>
      </p>
    {/if}
    {#each results as r (r.file + r.message)}
      <Notice tone={r.ok ? (r.verified || r.duplicate ? "success" : "warning") : "error"} variant="inline" title={r.file}>
        <div>{r.message}</div>
        {#if !r.ok && r.message.includes("no format matches")}<a href="/formats">Describe this file's format</a>{/if}
        {#each r.warnings as w (w)}<div class="small">{w}</div>{/each}
      </Notice>
    {/each}
  </section>

  <section>
    <h2>Read a PDF statement with a model <span class="muted small">scans, or a PDF taxfold can't read by itself. A CSV export is better if you can get one</span></h2>
    {#if !info.model.enabled}
      <p class="small muted">To read a scanned PDF statement, turn on AI in Settings and choose what reads PDFs. A bank's CSV export is always better if you can get one.</p>
    {:else}
      <div class="row">
        <label class="file"><span>PDF</span><input type="file" accept=".pdf" bind:files={pdf} onchange={() => (scan = null)} /></label>
        <label class="file"><span>Pages <span class="muted small">empty for all, or like 2, 1-3, 1,4</span></span><TextInput bind:value={scanPages} placeholder="all" ariaLabel="Pages" oninput={() => (scan = null)} /></label>
        <Button label="Show what would be sent" disabled={busy || !pdf?.length} onclick={() => readScan("preview")} />
        {#if scan && !scan.sent && !scan.blocked}
          <Button tone="info" surface="solid" label="Read it" busy={busy} onclick={() => readScan("send")} />
        {/if}
      </div>
      {#if scanError}<Notice tone="warning" variant="inline" message={scanError} />{/if}
      {#if scan && !scan.sent}
        <PromptPreview dest={scan} prompt={scan.prompt} what={scan.text ? `the text of ${scan.pages} page(s) of ${scan.file}, with account numbers hidden` : `${scan.pages} page image(s) of ${scan.file}`} />
      {/if}
      {#if scan?.sent}
        <Notice
          tone={scan.ok ? "success" : "warning"}
          variant="inline"
          title={scan.ok ? "Every row read and the balances reconcile" : "Check before importing"}
          message={[...scan.problems, ...scan.warnings].join(" ")}
        />
        {#if scan.rows.length}
          <Table ariaLabel="Rows read from the scan" unsorted>
            {#snippet header()}
              <TableHeaderCell label="Page" numeric />
              <TableHeaderCell label="Date" />
              <TableHeaderCell label="Description" />
              <TableHeaderCell label="Amount" numeric />
            {/snippet}
            {#each scan.rows as row, i (i)}
              <tr><td class="num">{row.page}</td><td>{row.date}</td><td>{row.description}</td><td class="num">{money(row.amount)}</td></tr>
            {/each}
          </Table>
          <div class="row">
            <Button tone="info" surface="solid" label="Import these rows" onclick={importScan} />
            <Button label="Download as CSV" onclick={downloadScan} />
          </div>
        {/if}
        {#if scanMsg}<Notice tone="success" variant="inline" message={scanMsg} />{/if}
      {/if}
    {/if}
  </section>

  <section>
    <h2>Imported files</h2>
    <Table ariaLabel="Imported files" unsorted>
      {#snippet header()}
        <TableHeaderCell label="File" />
        <TableHeaderCell label="Format" />
        <TableHeaderCell label="Records" numeric />
        <TableHeaderCell label="Trades" numeric />
        <TableHeaderCell label="Imported" />
      {/snippet}
      {#each info.files as f (f.hash)}
        <tr class="clickable" class:selected={opened === f.hash} title="Open this file" onclick={() => (opened = opened === f.hash ? null : f.hash)}><td><button type="button" class="linkish">{f.name}</button></td><td>{f.profile}</td><td class="num">{f.records}</td><td class="num">{f.trades}</td><td class="nowrap">{f.imported_at}</td></tr>
      {:else}
        <tr><td colspan="5" class="muted">None yet.</td></tr>
      {/each}
    </Table>
    {#if opened}
      {#key opened}<FileViewer hash={opened} onclose={() => (opened = null)} />{/key}
    {/if}
  </section>

  <section>
    <h2>Supported formats</h2>
    <Table ariaLabel="Supported formats" unsorted>
      {#snippet header()}
        <TableHeaderCell label="Format" />
        <TableHeaderCell label="Institution" />
        <TableHeaderCell label="Status" />
        <TableHeaderCell label="Notes" />
      {/snippet}
      {#each info.profiles as p (p.name)}
        <tr>
          <td class="mono">{p.name}</td>
          <td>{p.institution}</td>
          <td><Chip size="sm" tone={p.verified ? "success" : "warning"}>{p.custom ? "yours" : p.verified ? "verified" : "unverified"}</Chip></td>
          <td class="small">{p.notes}</td>
        </tr>
      {/each}
    </Table>
  </section>
{/if}

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  h2 {
    font-size: var(--font-size-md);
    display: flex;
    align-items: baseline;
    gap: var(--space-4);
  }
  .row {
    display: flex;
    gap: var(--space-5);
    align-items: end;
    flex-wrap: wrap;
  }
  .file {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    font-size: var(--font-size-sm);
  }
  .clickable {
    cursor: pointer;
  }
  .linkish {
    background: none;
    border: 0;
    padding: 0;
    font: inherit;
    color: inherit;
    text-decoration: underline;
    cursor: pointer;
    text-align: left;
  }
  .mono {
    font-family: var(--font-mono);
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
