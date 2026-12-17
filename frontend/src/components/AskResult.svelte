<script lang="ts">
  import type { Result } from "../lib/chat.svelte";
  import QueryCard from "./QueryCard.svelte";
  import WhatIfCard from "./WhatIfCard.svelte";
  import WhatIfManyCard from "./WhatIfManyCard.svelte";

  let { result }: { result: Result } = $props();
</script>

{#if result.card}
  <QueryCard title={result.card.title} chart={result.card.chart} x={result.card.x} y={result.card.y} sql={result.card.sql} />
{:else if result.whatif}
  <WhatIfCard sale={result.whatif} />
{:else if result.whatif_many}
  <WhatIfManyCard sale={result.whatif_many} />
{/if}
