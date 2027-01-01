// The assistant conversation. It lives outside the Ask page so that looking
// at another page and coming back does not lose it. Nothing is persisted.
import { request } from "./transport";
import type { AskWhatIfMany } from "../components/WhatIfManyCard.svelte";
import type { AskWhatIf } from "../components/WhatIfCard.svelte";
import type { ChartType } from "./chart";

export interface AskCard {
  title: string;
  sql: string;
  chart: ChartType;
  x: string;
  y: string;
}

export interface Prompt {
  system: string;
  user: string;
}

export interface Result {
  model: string;
  blocked?: string;
  prompt: Prompt;
  answer?: string;
  unverified: string[];
  card?: AskCard;
  whatif?: AskWhatIf;
  whatif_many?: AskWhatIfMany;
}

export interface Step {
  id: number;
  name: string;
  request: unknown;
  response?: unknown;
  error?: string;
  status: "running" | "done" | "failed" | "stopped";
}

export interface Turn {
  question: string;
  status: "running" | "done" | "stopped" | "failed";
  steps: Step[];
  /** Every prompt that went to the model for this question, retries included. */
  sent: Prompt[];
  /** The answer so far, while the model is still writing it. */
  partial: string;
  result?: Result;
  error?: string;
}

type Event =
  | { type: "prompt"; prompt: Prompt }
  | { type: "text"; text: string }
  | { type: "tool_call"; id: number; name: string; request: unknown }
  | { type: "tool_result"; id: number; response?: unknown; error?: string }
  | { type: "done"; result: Result }
  | { type: "error"; error: string };

export const chat = $state({
  year: 0,
  figure: "",
  draft: "",
  model: "",
  turns: [] as Turn[],
  /** Index of the turn whose result is open in the side panel, or -1. */
  panel: -1,
  /** The prompt sidebar: null is closed, -1 follows the draft, otherwise a turn. */
  prompt: null as number | null,
});

let controller: AbortController | null = null;

export function reset(): void {
  controller?.abort();
  controller = null;
  Object.assign(chat, { figure: "", draft: "", turns: [], panel: -1, prompt: null });
}

export function busy(): boolean {
  return chat.turns.at(-1)?.status === "running";
}

export function stop(): void {
  controller?.abort();
}

/** What a later question is told about an earlier turn. */
function summary(r: Result): string {
  if (r.card) return `(Showed "${r.card.title}" as ${r.card.chart} using: ${r.card.sql})`;
  if (r.whatif) return `(Showed the tax on selling some ${r.whatif.asset}.)`;
  if (r.whatif_many) return `(Showed the tax on selling ${r.whatif_many.sales.map((s) => s.asset).join(" and ")} together.)`;
  return r.answer ?? "";
}

function history(): { question: string; answer: string }[] {
  return chat.turns.filter((x) => x.status === "done" && x.result).map((x) => ({ question: x.question, answer: summary(x.result!) }));
}

/** preview asks taxfold what it would send for a question, without sending it. */
export async function preview(question: string, signal: AbortSignal): Promise<Prompt> {
  const res = await request("/api/ask", {
    method: "POST",
    headers: { "Content-Type": "application/json", Accept: "application/json" },
    body: JSON.stringify({ year: chat.year, figure: chat.figure, question, history: history(), preview: true }),
    signal,
  });
  const body = await res.json();
  if (!res.ok) throw new Error(body?.error ?? `${res.status} ${res.statusText}`);
  return (body as Result).prompt;
}

export function send(question: string): void {
  question = question.trim();
  if (!question || busy()) return;
  chat.draft = "";
  chat.turns.push({ question, status: "running", steps: [], sent: [], partial: "" });
  void run();
}

function apply(t: Turn, e: Event): void {
  switch (e.type) {
    case "prompt":
      t.sent.push(e.prompt);
      t.partial = "";
      break;
    case "text":
      t.partial += e.text;
      break;
    case "tool_call":
      t.partial = "";
      t.steps.push({ id: e.id, name: e.name, request: e.request, status: "running" });
      break;
    case "tool_result": {
      const s = t.steps.find((x) => x.id === e.id);
      if (s) Object.assign(s, { response: e.response, error: e.error, status: e.error ? "failed" : "done" });
      break;
    }
    case "error":
      Object.assign(t, { status: "failed", error: e.error });
      break;
    case "done":
      t.result = e.result;
      if (e.result.model) chat.model = e.result.model;
      if (e.result.blocked) Object.assign(t, { status: "failed", error: `The assistant needs a model. ${e.result.blocked}` });
      else t.status = "done";
  }
}

async function run(): Promise<void> {
  const t = chat.turns.at(-1)!;
  const mine = (controller = new AbortController());
  try {
    const res = await request("/api/ask/stream", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ year: chat.year, figure: chat.figure, question: t.question, history: history() }),
      signal: mine.signal,
    });
    if (res.status === 401) throw new Error("Your session has ended. Open the link `taxfold serve` printed.");
    if (!res.ok || !res.body) throw new Error(((await res.json().catch(() => null)) as { error?: string } | null)?.error ?? `${res.status} ${res.statusText}`);
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let buffered = "";
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffered += value;
      const lines = buffered.split("\n");
      buffered = lines.pop()!;
      for (const line of lines) if (line.trim()) apply(t, JSON.parse(line) as Event);
    }
    if (t.status === "running") throw new Error("The connection to taxfold closed before it answered.");
  } catch (e) {
    if (mine.signal.aborted) t.status = "stopped";
    else Object.assign(t, { status: "failed", error: (e as Error).message });
  }
  for (const s of t.steps) if (s.status === "running") s.status = "stopped";
  if (controller === mine) controller = null;
}
