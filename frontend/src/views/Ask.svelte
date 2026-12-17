<script lang="ts">
  import { Button, Disclosure, Markdown, Notice, SelectDropdown, Spinner } from "@kenn-io/kit-ui";
  import { FileText, PanelRightOpen, Plus, Send, Sparkles, Square, X } from "@lucide/svelte";
  import { tick } from "svelte";
  import AskResult from "../components/AskResult.svelte";
  import { get, post } from "../lib/api";
  import { busy, chat, preview, reset, send, stop, type Prompt, type Step } from "../lib/chat.svelte";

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
  const open = $derived(chat.prompt === null ? chat.turns[chat.panel]?.result : undefined);

  // What taxfold would send for the question being typed.
  let upcoming = $state<Prompt | null>(null);
  let previewError = $state("");
  const draft = $derived(chat.draft.trim());
  $effect(() => {
    if (chat.prompt !== -1 || !draft) {
      upcoming = null;
      previewError = "";
      return;
    }
    void [chat.figure, chat.year, chat.turns.length, running];
    const q = draft;
    const c = new AbortController();
    const timer = setTimeout(() => {
      preview(q, c.signal)
        .then((p) => ([upcoming, previewError] = [p, ""]))
        .catch((e: Error) => {
          if (!c.signal.aborted) previewError = e.message;
        });
    }, 300);
    return () => {
      clearTimeout(timer);
      c.abort();
    };
  });
  const shownTurn = $derived(chat.prompt === null || (chat.prompt === -1 && draft) ? undefined : chat.prompt === -1 ? chat.turns.at(-1) : chat.turns[chat.prompt]);
  const shown = $derived(chat.prompt === -1 && draft ? (upcoming ? [upcoming] : []) : (shownTurn?.sent ?? []));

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
  // Typing # offers the tables a question can be pointed at.
  let input = $state<HTMLTextAreaElement>();
  let caret = $state(0);
  let choice = $state(0);
  let dismissed = $state("");
  let counts = $state<number[]>([]);
  const tag = $derived(chat.figure ? null : /(?:^|\s)#(\w*)$/.exec(chat.draft.slice(0, caret)));
  const tables = $derived(
    !tag || dismissed === chat.draft
      ? []
      : [
          { name: "payments", about: "Dividends, interest, fees and other money in or out" },
          { name: "trades", about: "Buys and sales of shares, funds and crypto" },
        ]
          .map((t, i) => ({ ...t, rows: counts[i] }))
          .filter((t) => t.name.startsWith(tag[1]!.toLowerCase()) && t.name !== tag[1]!),
  );
  const tagging = $derived(tables.length > 0);
  $effect(() => {
    if (!tagging) return;
    post<{ rows: number[][] }>("/api/query", { sql: "SELECT (SELECT count(*) FROM payments), (SELECT count(*) FROM trades)" })
      .then((r) => (counts = r.rows[0] ?? []))
      .catch(() => (counts = []));
  });
  function track() {
    caret = input?.selectionStart ?? 0;
  }
  function pick(name: string) {
    if (!tag) return;
    const before = chat.draft.slice(0, caret - tag[1]!.length) + name + " ";
    chat.draft = before + chat.draft.slice(caret).replace(/^ /, "");
    caret = before.length;
    choice = 0;
    void tick().then(() => {
      input?.focus();
      input?.setSelectionRange(before.length, before.length);
    });
  }

  function onkeydown(e: KeyboardEvent) {
    if (tagging && !e.isComposing) {
      const at = Math.min(choice, tables.length - 1);
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        choice = (at + (e.key === "ArrowDown" ? 1 : tables.length - 1)) % tables.length;
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        pick(tables[at]!.name);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        dismissed = chat.draft;
        return;
      }
    }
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
          {#if t.sent.length > 0}
            <div class="view"><Button size="sm" onclick={() => (chat.prompt = i)}><FileText size={13} /> View prompt</Button></div>
          {/if}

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

          {#if t.status === "running" && t.partial.trim()}
            <div class="assistant"><Markdown source={t.partial} /></div>
          {:else if t.status === "running"}
            <p class="thinking muted small"><Spinner /> {t.steps.length ? "Working…" : "Thinking…"}</p>
          {:else if t.status === "failed"}
            <Notice tone="error" variant="inline" message={t.error ?? "Something went wrong."} />
          {:else if t.status === "stopped"}
            <p class="muted small">Stopped</p>
          {:else if t.result}
            {#if t.result.card || t.result.whatif || t.result.whatif_many}
              {#if open && chat.panel === i}
                <p class="muted small">Open in the panel →</p>
              {:else}
                <div class="result">
                  <AskResult result={t.result} />
                  <div><Button size="sm" onclick={() => ([chat.panel, chat.prompt] = [i, null])}><PanelRightOpen size={14} /> Open in panel</Button></div>
                </div>
              {/if}
            {/if}
            {#if t.result.answer}
              <div class="assistant"><Markdown source={t.result.answer} /></div>
              {#if t.result.unverified.length > 0}
                <Notice tone="warning" variant="inline" message={`Check this: ${t.result.unverified.join(", ")} is not a number taxfold gave the model.`} />
              {/if}
            {/if}
          {/if}
        {/each}
      </div>
    </div>

    <div class="composer">
      <div class="column">
        <form class="box" onsubmit={(e) => { e.preventDefault(); if (running) stop(); else ask(chat.draft); }}>
          {#if tagging}
            <div class="tags" role="presentation" onmousedown={(e) => e.preventDefault()}>
              {#each tables as t, n (t.name)}
                <Button tone={n === Math.min(choice, tables.length - 1) ? "info" : undefined} onclick={() => pick(t.name)}>
                  <span class="tag">
                    <strong>#{t.name}</strong>
                    <span class="small">{t.about}{t.rows === undefined ? "" : ` · ${t.rows} ${t.rows === 1 ? "row" : "rows"}`}</span>
                  </span>
                </Button>
              {/each}
            </div>
          {/if}
          <textarea bind:this={input} bind:value={chat.draft} {onkeydown} oninput={track} onkeyup={track} onclick={track} rows="2" placeholder={chat.figure ? "Ask a question…" : "Ask a question… (# to tag a table)"} aria-label="Your question"></textarea>
          {#if running}
            <Button type="submit" surface="solid"><Square size={14} /> Stop</Button>
          {:else}
            <Button type="submit" tone="info" surface="solid" disabled={!draft}><Send size={14} /> Send</Button>
          {/if}
        </form>
        <div class="under">
          <SelectDropdown title="What to ask about" {options} value={chat.figure} onchange={(v: string) => (chat.figure = v)} />
          {#if chat.model}<span class="muted small model">{chat.model}</span>{/if}
          <div class="row">
            <Button size="sm" onclick={() => (chat.prompt = chat.prompt === -1 ? null : -1)}><FileText size={14} /> Prompt</Button>
            {#if chat.turns.length > 0}
              <Button size="sm" onclick={reset}><Plus size={14} /> New chat</Button>
            {/if}
          </div>
        </div>
      </div>
    </div>
  </div>

  {#if chat.prompt !== null}
    <aside class="sidebar" aria-label="Prompt">
      <div class="side-bar">
        <strong>{chat.prompt === -1 && draft ? "Will be sent" : shown.length ? "Was sent" : "Prompt"}</strong>
        <Button size="sm" onclick={() => (chat.prompt = null)}><X size={14} /> Close</Button>
      </div>
      {#if previewError}
        <Notice tone="error" variant="inline" message={previewError} />
      {:else if shown.length === 0}
        <p class="muted small">{draft && chat.prompt === -1 ? "Loading…" : "Start typing a question and what will be sent to the model shows here."}</p>
      {:else}
        {#if shownTurn}<p class="muted small">For: {shownTurn.question}</p>{/if}
        {#each shown as p, n (n)}
          {#if shown.length > 1}<span class="heading">{n === 0 ? "First try" : "Retry, after the query failed"}</span>{/if}
          <span class="heading">Your question and data</span>
          <pre class="full">{p.user}</pre>
          <Disclosure title="Instructions to the model">
            <pre class="full">{p.system}</pre>
          </Disclosure>
        {/each}
      {/if}
    </aside>
  {/if}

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
  .view {
    align-self: flex-end;
    margin-top: calc(-1 * var(--space-2));
  }
  .sidebar {
    order: 1;
    flex: 0 0 min(400px, 42%);
    min-width: 0;
    overflow: auto;
    padding: var(--space-4) var(--space-5);
    display: flex;
    flex-direction: column;
    gap: var(--space-4);
    border-left: 1px solid var(--border-default);
    background: var(--bg-surface);
  }
  .sidebar p {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .side-bar {
    display: flex;
    align-items: center;
    justify-content: space-between;
  }
  .sidebar .heading {
    font-size: var(--font-size-xs);
  }
  pre.full {
    max-height: none;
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
  .tags {
    position: absolute;
    bottom: calc(100% + var(--space-2));
    left: 0;
    z-index: 1;
    display: flex;
    flex-direction: column;
    align-items: stretch;
    gap: var(--space-1);
    padding: var(--space-2);
    border: 1px solid var(--border-default);
    border-radius: var(--radius-md);
    background: var(--bg-surface);
  }
  .tags :global(button) {
    height: auto;
    justify-content: flex-start;
    padding-block: var(--space-2);
  }
  .tag {
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    text-align: left;
  }
  .box {
    position: relative;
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
