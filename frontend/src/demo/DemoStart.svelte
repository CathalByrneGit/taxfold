<script lang="ts">
  import { Button, Spinner } from "@kenn-io/kit-ui";

  // start.ts drives this through the two functions below.
  let text = $state("Starting the demo…");
  let failed = $state(false);

  const mb = (n: number) => (n / 1048576).toFixed(1);

  export function progress(loaded: number, total: number) {
    text = total > 0 ? `Starting the demo… ${mb(loaded)} of ${mb(total)} MB` : "Starting the demo…";
  }
  export function fail() {
    failed = true;
  }
</script>

<div class="start">
  {#if failed}
    <p role="alert">The demo could not start. It needs an up-to-date browser and a working connection.</p>
    <Button label="Try again" onclick={() => location.reload()} />
  {:else}
    <Spinner label="Starting the demo" />
    <p role="status">{text}</p>
  {/if}
</div>

<style>
  .start {
    min-height: 100vh;
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--space-5);
    padding: var(--space-6);
    text-align: center;
  }
  p {
    margin: 0;
    color: var(--text-primary);
  }
</style>
