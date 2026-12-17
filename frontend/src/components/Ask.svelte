<script lang="ts">
  import { Button, DetailDrawer, Disclosure, Markdown, Notice, SelectDropdown, Spinner, TextInput } from "@kenn-io/kit-ui";
  import { Sparkles } from "@lucide/svelte";
  import QueryCard from "./QueryCard.svelte";
  import WhatIfCard, { type AskWhatIf } from "./WhatIfCard.svelte";
  import WhatIfManyCard, { type AskWhatIfMany } from "./WhatIfManyCard.svelte";
  import type { ChartType } from "../lib/chart";
  import { get, post } from "../lib/api";
  import { navigate } from "../lib/router.svelte";

  let { year, page }: { year: number; page: string } = $props();

  interface AskCard {
    title: string;
    sql: string;
    chart: ChartType;
    x: string;
    y: string;
  }
  interface Result {
    card?: AskCard;
    whatif?: AskWhatIf;
    whatif_many?: AskWhatIfMany;
    model: string;
    endpoint: string;
    local: boolean;
    blocked?: string;
    prompt: { system: string; user: string; sha256: string };
    needs_confirm: boolean;
    conversation?: string;
    answer?: string;
    unverified: string[];
  }
  interface Turn {
    question: string;
    card?: AskCard;
    whatif?: AskWhatIf;
    whatif_many?: AskWhatIfMany;
    answer: string;
    unverified: string[];
  }

  let open = $state(false);
  let figures = $state<{ id: string; label: string; amount: string }[]>([]);
  let figure = $state("");
  let question = $state("");
  let turns = $state<Turn[]>([]);
  let conversation = $state("");
  let pending = $state<{ question: string; result: Result } | null>(null);
  let waiting = $state("");
  let blocked = $state("");
  let error = $state("");
  // Bumped when the chat is cleared, so a slow answer to the old one is dropped.
  let generation = 0;

  function reset() {
    generation++;
    turns = [];
    conversation = "";
    pending = null;
    waiting = "";
    blocked = "";
    error = "";
  }

  // A chat is about one tax year, and so is the agreement to send it.
  $effect(() => {
    const y = year;
    reset();
    figure = "";
    figures = [];
    if (open && y)
      get<{ id: string; label: string; amount: string }[]>(`/api/ask/figures?year=${y}`)
        .then((f) => (figures = f))
        .catch(() => (figures = []));
  });

  const byPage: Record<string, string[]> = {
    checklist: ["What do I need to do for this year?", "Which of these warnings matter most?"],
    sheet: ["What goes on my return this year?"],
    checks: ["What do these warnings mean?"],
    income: ["How does my pay affect the tax on my dividends?"],
    plan: ["Do I have any gains or losses so far this year?"],
  };
  const suggestions = $derived(figure ? ["Explain this number", "Which payments or trades is this from?"] : [...(byPage[page] ?? ["Summarise my tax for this year"]), "Chart my dividends by month"]);
  const options = $derived([{ value: "", label: `My ${year} tax overall` }, ...figures.map((f) => ({ value: f.id, label: `${f.label} (${f.amount})` }))]);

  async function send(q: string, confirm = "") {
    q = q.trim();
    if (!q || waiting) return;
    const mine = generation;
    waiting = q;
    pending = null;
    error = "";
    blocked = "";
    try {
      const res = await post<Result>("/api/ask", {
        year,
        figure,
        question: q,
        conversation,
        confirm,
        history: turns.map((t) => ({ question: t.question, answer: t.answer })),
      });
      if (mine !== generation) return;
      if (res.blocked) blocked = res.blocked;
      else if (res.needs_confirm) pending = { question: q, result: res };
      else {
        // A follow-up such as "make that a pie" needs the query that was shown.
        let answer = res.answer ?? "";
        if (res.card) answer = `(Showed "${res.card.title}" as ${res.card.chart} using: ${res.card.sql})`;
        else if (res.whatif) answer = `(Showed the tax on selling some ${res.whatif.asset}.)`;
        else if (res.whatif_many) answer = `(Showed the tax on selling ${res.whatif_many.sales.map((s) => s.asset).join(" and ")} together.)`;
        turns.push({ question: q, answer, card: res.card, whatif: res.whatif, whatif_many: res.whatif_many, unverified: res.unverified });
        conversation = res.conversation ?? "";
        question = "";
      }
    } catch (e) {
      if (mine === generation) error = (e as Error).message;
    }
    if (mine === generation) waiting = "";
  }
</script>

{#if !open}
  <div class="launcher">
    <Button tone="info" surface="solid" onclick={() => (open = true)}><Sparkles size={16} /> Ask</Button>
  </div>
{:else}
  <DetailDrawer title="Ask about your tax" width="min(520px, 100vw)" onclose={() => (open = false)}>
    <div class="ask">
      <label class="about">
        <span class="muted small">About</span>
        <SelectDropdown title="What to ask about" {options} value={figure} onchange={(v: string) => (figure = v)} />
      </label>

      {#each turns as t, i (i)}
        <p class="question">{t.question}</p>
        {#if t.card}
          <QueryCard title={t.card.title} chart={t.card.chart} x={t.card.x} y={t.card.y} sql={t.card.sql} />
        {:else if t.whatif}
          <WhatIfCard sale={t.whatif} />
        {:else if t.whatif_many}
          <WhatIfManyCard sale={t.whatif_many} />
        {:else}
          <div class="answer"><Markdown source={t.answer} /></div>
        {/if}
        {#if t.unverified.length > 0}
          <Notice tone="warning" variant="inline" message={`Check this: ${t.unverified.join(", ")} is not a number taxfold gave the model.`} />
        {/if}
      {/each}

      {#if waiting}
        <p class="question">{waiting}</p>
        <p class="thinking muted small"><Spinner /> Thinking. The first answer takes longest, while the model loads.</p>
      {:else if pending}
        <p class="question">{pending.question}</p>
        <Notice tone="info" variant="inline" message={`This goes to ${pending.result.model}, on this computer. taxfold will only ask you once for this chat.`} />
        <Disclosure title="See what it will be sent">
          <pre>{pending.result.prompt.system}

{pending.result.prompt.user}</pre>
        </Disclosure>
        <div class="row">
          <Button tone="info" surface="solid" onclick={() => pending && send(pending.question, pending.result.prompt.sha256)}>Send</Button>
          <Button onclick={() => (pending = null)}>Cancel</Button>
        </div>
      {:else if blocked}
        <Notice tone="info" variant="inline" message={`The assistant needs a model. ${blocked}`} />
        <div class="row"><Button onclick={() => { open = false; navigate(`/settings?year=${year}`); }}>Open Settings</Button></div>
      {:else if turns.length === 0}
        <p class="muted small">It explains the numbers taxfold has worked out, and can make tables and charts of your payments and trades. It can't change anything, and it can get things wrong, so check the query behind a chart.</p>
        <div class="suggestions">
          {#each suggestions as s (s)}
            <Button size="sm" onclick={() => send(s)}>{s}</Button>
          {/each}
        </div>
      {/if}
      {#if error}
        <Notice tone="error" variant="inline" message={error} />
      {/if}
    </div>
    {#snippet footer()}
      <form class="composer" onsubmit={(e) => { e.preventDefault(); void send(question); }}>
        <TextInput bind:value={question} placeholder="Ask a question" ariaLabel="Your question" />
        <Button type="submit" tone="info" surface="solid" disabled={!!waiting || !question.trim()}>Ask</Button>
        {#if turns.length > 0}<Button onclick={reset}>New chat</Button>{/if}
      </form>
    {/snippet}
  </DetailDrawer>
{/if}

<style>
  .launcher {
    position: fixed;
    right: var(--space-6);
    bottom: var(--space-6);
    z-index: 20;
  }
  .ask {
    display: flex;
    flex-direction: column;
    gap: var(--space-5);
    padding: var(--space-5);
  }
  .about {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .question {
    margin: 0;
    align-self: flex-end;
    max-width: 90%;
    padding: var(--space-3) var(--space-4);
    border-radius: var(--radius-md);
    background: var(--bg-inset);
  }
  .answer {
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .thinking {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    margin: 0;
  }
  .row,
  .suggestions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }
  pre {
    margin: 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-size: var(--font-size-xs);
  }
  .composer {
    display: flex;
    gap: var(--space-3);
    width: 100%;
  }
  .composer > :global(:first-child) {
    flex: 1;
    min-width: 0;
  }
</style>
