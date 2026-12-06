<script lang="ts">
  import { Tooltip } from "@kenn-io/kit-ui";
  import type { Term } from "../lib/glossary";

  let { term, text }: { term: Term; text: string } = $props();
  const host = $derived(new URL(term.source).hostname.replace(/^www\./, ""));
</script>

{#snippet tip()}
  <span class="tip">
    <strong>{term.term}</strong>
    <span>{term.text}</span>
    <span class="muted small">Source: {host}</span>
  </span>
{/snippet}
<!-- Tooltip leaves a space after its trigger; inside a flex box it is not
     drawn, so no gap shows before the punctuation that follows. -->
<span class="wrap"><Tooltip focusable align="start" content={tip}><span class="term">{text}</span></Tooltip></span>

<style>
  .term {
    text-decoration: underline dotted;
    text-underline-offset: 3px;
    cursor: help;
  }
  .wrap {
    display: inline-flex;
    align-items: baseline;
  }
  .tip {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
    text-align: left;
    white-space: normal;
  }
</style>
