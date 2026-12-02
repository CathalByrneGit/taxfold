// Types for taxfold's JSON API (internal/web) and the helpers every view
// uses. Amounts arrive as integer minor units; they are formatted here with
// integer arithmetic only (AGENTS.md #1), never as floating-point euros.

export interface Amount {
  Minor: number;
  Currency: string;
}

export interface Meta {
  years: number[];
  year: number;
  queued: number;
  notice: string;
}

export interface Figure {
  id: string;
  label: string;
  form?: string;
  amount: Amount;
  sources: string[];
  rules: string[];
  note?: string;
}

export interface Task {
  id: string;
  title: string;
  detail: string;
  due?: string;
  source?: string;
}

export interface Flag {
  id: string;
  message: string;
  refs?: string[];
}

export interface Disposal {
  trade_id: string;
  date: string;
  asset: string;
  qty: number;
  proceeds: Amount;
  cost: Amount;
  gain: Amount;
  period: string;
  restricted_loss: Amount;
  restricted_used: Amount;
}

export interface RuleValue {
  id: string;
  label: string;
  value: number;
  unit: string;
  source: string;
}

export interface Report {
  year: number;
  notice: string;
  figures: Figure[];
  tasks: Task[];
  flags: Flag[];
  disposals: Disposal[];
  rules: RuleValue[];
}

export interface HoldingLot {
  trade_id: string;
  date: string;
  qty: number;
  cost: Amount;
}

export interface PlanHolding {
  asset: string;
  class?: string;
  qty: number;
  cost: Amount;
  lots: HoldingLot[];
  break_even?: string;
  tax_free_up_to?: string;
  recent: HoldingLot[];
  price_id?: string;
  price?: string;
  value?: Amount;
  unrealised?: Amount;
}

export interface Plan {
  year: number;
  as_of: string;
  open: boolean;
  notice: string;
  gains: Amount;
  losses: Amount;
  losses_carried: Amount;
  net: Amount;
  exemption: Amount;
  tax_free: Amount;
  tax_free_note: string;
  payments: { window: string; due: string; past: boolean; source: string }[];
  holdings_as_of: string;
  holdings: PlanHolding[];
  warnings: string[];
}

export interface SummaryInst {
  institution: string;
  interest: Amount;
  dividends: Amount;
  fund_distributions: Amount;
  fees: Amount;
  records: number;
}

export interface SummaryYear {
  year: number;
  interest: Amount;
  dividends: Amount;
  fund_distributions: Amount;
  other_income: Amount;
  fees: Amount;
  gains: Amount;
  losses: Amount;
  disposals: number;
  institutions: SummaryInst[];
}

export interface Summary {
  years: SummaryYear[];
  not_in_eur: number;
  fees_notes: string[];
  notice: string;
}

export interface Explanation {
  figure: Figure;
  records: { id: string; date: string; description: string; institution: string; amount: Amount; kind: string }[];
  trades: { id: string; date: string; asset: string; side: string; qty: number; total: Amount }[];
  rules: RuleValue[];
}

/** get fetches a JSON API path, throwing the server's error message. */
export async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Accept: "application/json" } });
  if (res.status === 401) throw new Error("Your session has ended. Open the link `taxfold serve` printed.");
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error((body && body.error) || `${res.status} ${res.statusText}`);
  return body as T;
}

const grouping = new Intl.NumberFormat("en-IE", { maximumFractionDigits: 0 });

/** money formats minor units as "€1,234.56" (or "USD 12.00"), integers only. */
export function money(a: Amount | null | undefined): string {
  if (!a) return "";
  const neg = a.Minor < 0;
  const abs = Math.abs(a.Minor);
  const whole = Math.trunc(abs / 100);
  const cents = String(abs % 100).padStart(2, "0");
  const text = `${grouping.format(whole)}.${cents}`;
  const sym = a.Currency === "EUR" ? "€" : `${a.Currency} `;
  return `${neg ? "−" : ""}${sym}${text}`;
}

/** qty formats a fixed-point quantity (8 decimals), trimming zeros. */
export function qty(q: number): string {
  const neg = q < 0;
  const abs = Math.abs(q);
  const whole = Math.trunc(abs / 1e8);
  const frac = String(abs % 1e8).padStart(8, "0").replace(/0+$/, "");
  return `${neg ? "−" : ""}${grouping.format(whole)}${frac ? "." + frac : ""}`;
}

/** ruleValue formats a rule's value by its unit, as the report does. */
export function ruleValue(v: RuleValue): string {
  switch (v.unit) {
    case "bps":
      return `${Math.trunc(v.value / 100)}${v.value % 100 ? "." + String(v.value % 100).padStart(2, "0") : ""}%`;
    case "ppm": {
      const frac = String(v.value % 10000).padStart(4, "0").replace(/0+$/, "");
      return `${Math.trunc(v.value / 10000)}${frac ? "." + frac : ""}%`;
    }
    case "days":
      return `${v.value} days`;
    case "EUR cents":
      return money({ Minor: v.value, Currency: "EUR" });
    default:
      return `${v.value} ${v.unit}`;
  }
}
