<script lang="ts">
  import { glossary, segment, type Term as TermDef } from "../lib/glossary";
  import Term from "./Term.svelte";

  /** Text from the server, with the terms it names explained on hover. */
  let { text }: { text: string } = $props();
  let terms = $state<TermDef[]>([]);
  $effect(() => {
    glossary().then((t) => (terms = t));
  });
  const parts = $derived(segment(text, terms));
</script>

{#each parts as p, i (i)}{#if p.term}<Term term={p.term} text={p.text} />{:else}{p.text}{/if}{/each}
