<script lang="ts">
  import { Button } from "@kenn-io/kit-ui";
</script>

<div class="banner" role="note">
  <p>Demo: an invented person's 2026, as seen on 1 December 2026. Nothing is uploaded or saved. Not tax advice.</p>
  <div class="actions">
    <Button size="sm" label="Start again" onclick={() => location.reload()} />
    <a href="https://github.com/CathalByrneGit/taxfold#install" target="_blank" rel="noopener">Install taxfold</a>
  </div>
</div>

<style>
  .banner {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3) var(--space-5);
    padding: var(--space-3) var(--space-5);
    background: var(--bg-surface);
    border-bottom: 1px solid var(--border-default);
    font-size: var(--font-size-sm);
  }
  p {
    margin: 0;
    flex: 1 1 24rem;
    min-width: 0;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: var(--space-4);
  }
</style>
