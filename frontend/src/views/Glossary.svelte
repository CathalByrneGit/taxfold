<script lang="ts">
  import { EmptyState, SearchInput, Spinner } from "@kenn-io/kit-ui";
  import { glossary, type Term } from "../lib/glossary";

  let terms = $state<Term[] | null>(null);
  let q = $state("");
  $effect(() => {
    glossary().then((t) => (terms = t));
  });
  const shown = $derived(
    (terms ?? []).filter((t) => {
      const s = q.trim().toLowerCase();
      return !s || t.term.toLowerCase().includes(s) || t.text.toLowerCase().includes(s);
    }),
  );
</script>

{#if !terms}
  <Spinner />
{:else}
  <p class="muted">The tax terms taxfold uses, in plain English. Hover over an underlined term anywhere in taxfold to see its meaning.</p>
  <div class="search"><SearchInput bind:value={q} placeholder="Search terms" /></div>
  {#if shown.length}
    <dl>
      {#each shown as t (t.id)}
        <div id={t.id}>
          <dt>{t.term}</dt>
          <dd>{t.text} <a class="small" href={t.source} target="_blank" rel="noreferrer">Source</a></dd>
        </div>
      {/each}
    </dl>
  {:else}
    <EmptyState title="No term matches" />
  {/if}
{/if}

<style>
  .search {
    max-width: 360px;
  }
  dl {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
    margin: 0;
  }
  dt {
    font-weight: 600;
  }
  dd {
    margin: var(--space-2) 0 0;
    max-width: 72ch;
  }
</style>
