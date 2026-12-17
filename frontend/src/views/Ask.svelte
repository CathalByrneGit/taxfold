<script lang="ts">
  import { Button, Disclosure, Markdown, Notice, SelectDropdown, Spinner } from "@kenn-io/kit-ui";
  import { PanelRightOpen, Plus, Send, Sparkles, Square, X } from "@lucide/svelte";
  import { tick } from "svelte";
  import AskResult from "../components/AskResult.svelte";
  import { get } from "../lib/api";
  import { busy, cancel, chat, confirm, reset, send, stop, type Step } from "../lib/chat.svelte";

  let { year }: { year: number } = $props();

  let figures = $state<{ id: string; label: string; amount: string }[]>([]);

  // A chat is about one tax year, and so is the agreement to send it.
  $effect(() => {
    const y = year;
    if (chat.year !== y) {
      reset();
      chat.year = y;
    }
    get<{ id: string; label: string; amount: string }[]>(`/api/ask/figures?year=${y}`)
      .then((f) => (figures = f))
      .catch(() => (figures = []));
  });

  const options = $derived([{ value: "", label: `My ${year} tax overall` }, ...figures.map((f) => ({ value: f.id, label: `${f.label} (${f.amount})` }))]);
  const suggestions = $derived(
    chat.figure
      ? ["Explain this number", "Which payments or trades is this from?"]
      : ["Chart my dividends by month", "What were my biggest payments this year?", "What do I need to do for this year?", "What if I sold half my shares?"],
  );

  const running = $derived(busy());
  const waiting = $derived(chat.turns.at(-1)?.status === "confirm");
  const open = $derived(chat.turns[chat.panel]?.result);

  // Keep the newest message in view, unless the person has scrolled up to read.
  let scroller = $state<HTMLElement>();
  let pinned = true;
  function onscroll() {
    if (scroller) pinned = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80;
  }
  $effect(() => {
    void JSON.stringify(chat.turns);
    if (!pinned) return;
    void tick().then(() => scroller?.scrollTo({ top: scroller.scrollHeight }));
  });

  function ask(q: string) {
    pinned = true;
    send(q);
  }
  function onkeydown(e: KeyboardEvent) {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      ask(chat.draft);
    }
  }

  const pretty = (v: unknown) => JSON.stringify(v, null, 2);
  const label: Record<Step["status"], string> = { running: "running…", done: "done", failed: "failed", stopped: "stopped" };
</script>

<div class="page" class:split={!!open}>
  <div class="chat">
    <div class="messages" bind:this={scroller} {onscroll}>
      <div class="column">
        {#if chat.turns.length === 0}
          <div class="empty">
            <span class="mark"><Sparkles size={28} /></span>
            <h2>Ask about your {year} money and tax</h2>
            <p class="muted">Chart your payments, look through your trades, or see the tax on a sale before you make it. It runs on this computer, can't change anything, and can get things wrong.</p>
            <div class="suggestions">
              {#each suggestions as s (s)}
                <Button size="sm" label={s} onclick={() => ask(s)} />
              {/each}
            </div>
          </div>
        {/if}

        {#each chat.turns as t, i (i)}
          <div class="user">{t.question}</div>

          {#each t.steps as s (s.id)}
            <div class="tool" class:failed={s.status === "failed"}>
              <Disclosure title={`${s.name} · ${label[s.status]}`}>
                <div class="payload">
                  <span class="heading">Request</span>
                  <pre>{pretty(s.request)}</pre>
                  {#if s.error}
                    <span class="heading">Error</span>
                    <pre>{s.error}</pre>
                  {:else if s.response !== undefined}
                    <span class="heading">Response</span>
                    <pre>{pretty(s.response)}</pre>
                  {/if}
                </div>
              </Disclosure>
            </div>
          {/each}

          {#if t.status === "running"}
            <p class="thinking muted small"><Spinner /> {t.steps.length ? "Working…" : "Thinking…"}</p>
          {:else if t.status === "confirm" && t.result}
            <div class="confirm">
              <p>This goes to <strong>{t.result.model}</strong>, on this computer. You'll only be asked once for this chat.</p>
              <Disclosure title="See what it will be sent">
                <pre>{t.result.prompt.system}

{t.result.prompt.user}</pre>
              </Disclosure>
              <div class="row">
                <Button tone="info" surface="solid" label="Send" onclick={confirm} />
                <Button label="Cancel" onclick={cancel} />
              </div>
            </div>
          {:else if t.status === "failed"}
            <Notice tone="error" variant="inline" message={t.error ?? "Something went wrong."} />
          {:else if t.status === "stopped"}
            <p class="muted small">Stopped</p>
          {:else if t.result}
            {#if t.result.answer}
              <div class="assistant"><Markdown source={t.result.answer} /></div>
              {#if t.result.unverified.length > 0}
                <Notice tone="warning" variant="inline" message={`Check this: ${t.result.unverified.join(", ")} is not a number taxfold gave the model.`} />
              {/if}
            {:else if chat.panel === i}
              <p class="muted small">Open in the panel →</p>
            {:else}
              <div class="result">
                <AskResult result={t.result} />
                <div><Button size="sm" onclick={() => (chat.panel = i)}><PanelRightOpen size={14} /> Open in panel</Button></div>
              </div>
            {/if}
          {/if}
        {/each}
      </div>
    </div>

    <div class="composer">
      <div class="column">
        <form class="box" onsubmit={(e) => { e.preventDefault(); if (running) stop(); else ask(chat.draft); }}>
          <textarea bind:value={chat.draft} {onkeydown} rows="2" placeholder="Ask a question…" aria-label="Your question"></textarea>
          {#if running}
            <Button type="submit" surface="solid"><Square size={14} /> Stop</Button>
          {:else}
            <Button type="submit" tone="info" surface="solid" disabled={!chat.draft.trim() || waiting}><Send size={14} /> Send</Button>
          {/if}
        </form>
        <div class="under">
          <SelectDropdown title="What to ask about" {options} value={chat.figure} onchange={(v: string) => (chat.figure = v)} />
          {#if chat.model}<span class="muted small model">{chat.model}</span>{/if}
          {#if chat.turns.length > 0}
            <Button size="sm" onclick={reset}><Plus size={14} /> New chat</Button>
          {/if}
        </div>
      </div>
    </div>
  </div>

  {#if open}
    <section class="panel" aria-label="Result">
      <div class="panel-bar"><Button size="sm" onclick={() => (chat.panel = -1)}><X size={14} /> Close panel</Button></div>
      {#key chat.panel}
        <AskResult result={open} />
      {/key}
    </section>
  {/if}
</div>

<style>
  .page {
    flex: 1;
    min-height: 0;
    display: flex;
  }
  .chat {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .split .chat {
    flex: 0 0 38%;
    min-width: 300px;
    border-right: 1px solid var(--border-default);
  }
  .panel {
    flex: 1;
    min-width: 0;
    overflow: auto;
    padding: var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    background: var(--bg-surface);
  }
  .panel-bar {
    display: flex;
    justify-content: flex-end;
  }
  .messages {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
  }
  .column {
    width: 100%;
    max-width: 820px;
    margin: 0 auto;
    padding: 0 var(--space-6);
    box-sizing: border-box;
  }
  .messages .column {
    min-height: 100%;
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding-top: var(--space-6);
    padding-bottom: var(--space-6);
  }
  .empty {
    margin: auto;
    max-width: 520px;
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: var(--space-4);
    text-align: center;
  }
  .empty h2,
  .empty p {
    margin: 0;
  }
  .empty h2 {
    font-size: var(--font-size-lg);
  }
  .mark {
    color: var(--accent-blue);
  }
  .suggestions {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: var(--space-3);
    margin-top: var(--space-3);
  }
  .user {
    align-self: flex-end;
    max-width: 80%;
    margin-top: var(--space-4);
    padding: var(--space-3) var(--space-5);
    border-radius: var(--radius-md);
    background: var(--accent-blue);
    color: var(--bg-surface);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .assistant {
    align-self: flex-start;
    max-width: 90%;
    min-width: 0;
    padding: var(--space-3) var(--space-5);
    border-radius: var(--radius-md);
    background: var(--bg-inset);
    overflow-wrap: anywhere;
  }
  .tool {
    min-width: 0;
    font-family: var(--font-mono);
    font-size: var(--font-size-xs);
  }
  .tool.failed {
    color: var(--accent-red);
  }
  .payload {
    display: flex;
    flex-direction: column;
    gap: var(--space-2);
  }
  .heading {
    color: var(--text-muted);
    text-transform: uppercase;
  }
  pre {
    margin: 0;
    max-height: 260px;
    overflow: auto;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    font-family: var(--font-mono);
    font-size: var(--font-size-xs);
    color: var(--text-primary);
  }
  .result {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
    min-width: 0;
  }
  .thinking {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    margin: 0;
  }
  .confirm {
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    padding: var(--space-4) var(--space-5);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
  }
  .confirm p {
    margin: 0;
  }
  .row {
    display: flex;
    gap: var(--space-3);
  }
  .composer {
    border-top: 1px solid var(--border-default);
    padding: var(--space-4) 0;
  }
  .composer .column {
    display: flex;
    flex-direction: column;
    gap: var(--space-3);
  }
  .box {
    display: flex;
    align-items: stretch;
    gap: var(--space-3);
  }
  textarea {
    flex: 1;
    min-width: 0;
    resize: none;
    padding: var(--space-3) var(--space-4);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
  }
  textarea:focus {
    outline: 2px solid var(--accent-blue);
    outline-offset: -1px;
  }
  .under {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    min-width: 0;
  }
  .split .model {
    display: none;
  }
  .model {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
</style>
