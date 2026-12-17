<script lang="ts">
  import { Button, Notice, Spinner, Table, TableHeaderCell, Tabs } from "@kenn-io/kit-ui";
  import { get, money, qty, type FileViewResult } from "../lib/api";

  let { hash, onclose }: { hash: string; onclose: () => void } = $props();
  let res = $state<FileViewResult | null>(null);
  let error = $state("");
  let tab = $state("");

  $effect(() => {
    res = null;
    error = "";
    get<FileViewResult>(`/api/files?hash=${encodeURIComponent(hash)}`)
      .then((r) => {
        res = r;
        tab = "file";
      })
      .catch((e: Error) => (error = e.message));
  });

  const tabs = $derived(
    res
      ? [
          { id: "file", label: "The file" },
          ...(res.records.length ? [{ id: "records", label: `Payments taxfold read (${res.records.length})` }] : []),
          ...(res.trades.length ? [{ id: "trades", label: `Trades taxfold read (${res.trades.length})` }] : []),
        ]
      : [],
  );
  const cap = 2000;
  const scrollTo = (el: HTMLElement) => {
    requestAnimationFrame(() => el.scrollIntoView({ block: "nearest", behavior: "smooth" }));
  };
</script>

<section {@attach scrollTo}>
  {#if error}
    <Notice tone="error" variant="inline" message={error} />
  {:else if !res}
    <Spinner />
  {:else}
    <div class="head">
      <h3>{res.file.name}</h3>
      <Button size="sm" label="Close" onclick={onclose} />
    </div>
    <Tabs {tabs} value={tab} onchange={(v: string) => (tab = v)} />
    <div class="scroll">
      {#if tab === "records"}
        <Table unsorted ariaLabel="Payments read from this file">
          {#snippet header()}
            <TableHeaderCell label="Row" numeric />
            <TableHeaderCell label="Date" />
            <TableHeaderCell label="Description" />
            <TableHeaderCell label="Amount" numeric />
            <TableHeaderCell label="Kind" />
          {/snippet}
          {#each res.records.slice(0, cap) as r (r.id)}
            <tr><td class="num">{r.row}</td><td class="nowrap">{r.date}</td><td>{r.description}</td><td class="num">{money(r.amount)}</td><td>{r.kind}</td></tr>
          {/each}
        </Table>
      {:else if tab === "trades"}
        <Table unsorted ariaLabel="Trades read from this file">
          {#snippet header()}
            <TableHeaderCell label="Row" numeric />
            <TableHeaderCell label="Date" />
            <TableHeaderCell label="Asset" />
            <TableHeaderCell label="What" />
            <TableHeaderCell label="Quantity" numeric />
            <TableHeaderCell label="Total" numeric />
          {/snippet}
          {#each res.trades.slice(0, cap) as t (t.id)}
            <tr><td class="num">{t.row}</td><td class="nowrap">{t.date}</td><td>{t.asset}</td><td>{t.side}</td><td class="num">{qty(t.qty)}</td><td class="num">{money(t.total)}</td></tr>
          {/each}
        </Table>
        {#if res.trades.length > cap}<p class="muted small">Showing the first {cap} of {res.trades.length}.</p>{/if}
      {:else if res.note}
        <Notice tone="info" variant="inline" message={res.note} />
      {:else}
        <Table unsorted ariaLabel="Contents of the file">
          {#snippet header()}
            {#each res!.header as h, i (i)}<TableHeaderCell label={h} />{/each}
          {/snippet}
          {#each res.rows as row, i (i)}
            <tr>{#each row as cell, j (j)}<td class="nowrap">{cell}</td>{/each}</tr>
          {/each}
        </Table>
        {#if res.total_rows > res.rows.length}<p class="muted small">Showing the first {res.rows.length} of {res.total_rows} rows.</p>{/if}
      {/if}
    </div>
  {/if}
</section>

<style>
  section {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
  }
  .head {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  h3 {
    font-size: var(--font-size-md);
  }
  .scroll {
    max-height: 60vh;
    overflow: auto;
  }
  .nowrap {
    white-space: nowrap;
  }
</style>
