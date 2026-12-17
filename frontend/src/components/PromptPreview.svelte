<script lang="ts">
  // What a model call would send and where: shown before anything is sent
  // (AGENTS.md #8).
  import { Disclosure, Notice } from "@kenn-io/kit-ui";
  import type { Destination, Prompt } from "../lib/api";

  let { dest, prompt, what }: { dest: Destination; prompt: Prompt | null; what: string } = $props();
</script>

{#if dest.blocked}
  <Notice tone="warning" variant="inline" title="Cannot send" message={dest.blocked} />
{:else}
  <Notice
    tone="info"
    variant="inline"
    title={dest.provider === "pdf-reader" ? "Ready to read" : "What would be sent"}
    message={dest.provider === "pdf-reader" ? `taxfold will read these pages itself${dest.model === "taxfold" ? ", without a model" : `, with ${dest.model}`}. Nothing leaves your computer.` : `${what} would go to ${dest.model} at ${dest.endpoint}, on this computer.${prompt ? ` ${prompt.rows} row(s); ${prompt.redacted} identifier(s) redacted.` : ""}`}
  />
{/if}
{#if prompt}
  <Disclosure title="Show the exact text">
    <pre class="prompt">{prompt.system}

{prompt.user}</pre>
  </Disclosure>
{/if}

<style>
  .prompt {
    white-space: pre-wrap;
    font-family: var(--font-mono);
    font-size: var(--font-size-xs);
    max-height: 320px;
    overflow: auto;
    margin: 0;
  }
</style>
