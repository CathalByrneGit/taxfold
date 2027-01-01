import { request } from "./transport";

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
  data_years: number[];
  rule_years: number[];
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
  name?: string;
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
  tax_free_qty?: number;
  tax_free_gain?: Amount;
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
  exemption_notes: { text: string; source: string }[];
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
  accounts: { account: string; from: string; to: string; days: number; average_balance: Amount; interest: Amount; effective_rate?: string }[];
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
  const res = await request(path, { headers: { Accept: "application/json" } });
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

/** post sends JSON to an API path and returns the reply, throwing its error. */
export async function post<T>(path: string, body: unknown): Promise<T> {
  return send<T>(path, { method: "POST", headers: { "Content-Type": "application/json", Accept: "application/json" }, body: JSON.stringify(body) });
}

/** download posts JSON and saves the file the server sends back. */
export async function download(path: string, body: unknown, fallbackName: string): Promise<void> {
  await save(await request(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }), fallbackName);
}

/** saveFile fetches a file with GET (a calendar, an evidence pack) and saves it. */
export async function saveFile(path: string, fallbackName: string): Promise<void> {
  await save(await request(path), fallbackName);
}

// save turns a file reply into a browser download, or throws the server's error.
async function save(res: Response, fallbackName: string): Promise<void> {
  if (res.status === 401) throw new Error("Your session has ended. Open the link `taxfold serve` printed.");
  if (!res.ok) {
    const err = await res.json().catch(() => null);
    throw new Error((err && err.error) || `${res.status} ${res.statusText}`);
  }
  const name = /filename="([^"]+)"/.exec(res.headers.get("Content-Disposition") ?? "")?.[1] ?? fallbackName;
  const url = URL.createObjectURL(await res.blob());
  const a = document.createElement("a");
  a.href = url;
  a.download = name;
  a.click();
  URL.revokeObjectURL(url);
}

/** upload posts a multipart form (files) and returns the reply. */
export async function upload<T>(path: string, form: FormData): Promise<T> {
  return send<T>(path, { method: "POST", headers: { Accept: "application/json" }, body: form });
}

async function send<T>(path: string, init: RequestInit): Promise<T> {
  const res = await request(path, init);
  if (res.status === 401) throw new Error("Your session has ended. Open the link `taxfold serve` printed.");
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error((body && body.error) || `${res.status} ${res.statusText}`);
  return body as T;
}

/** WithError is a result that also carries an error worth showing beside it. */
export interface WithError<T> {
  result: T | null;
  error?: string;
}

export interface TaxRecord {
  id: string;
  file_hash: string;
  row: number;
  profile: string;
  institution: string;
  account?: string;
  date: string;
  amount: Amount;
  description: string;
  kind: string;
  kind_by: string;
  withheld: Amount;
  balance?: Amount;
  version: number;
}

export interface Trade {
  row: number;
  id: string;
  date: string;
  asset: string;
  side: string;
  qty: number;
  total: Amount;
  class?: string;
  isin?: string;
  from?: string;
  scheme?: string;
  paid?: Amount;
}

export interface RecordsView {
  records: TaxRecord[];
  queued: Record<string, string>;
  trades: Trade[];
  kinds: string[];
  names: Record<string, string>;
  edits: Record<string, TradeEdit>;
}

export interface TradeEdit {
  id: string;
  side: string;
  note?: string;
}

export interface WhatIfManyResult {
  year: number;
  date: string;
  sales: { asset: string; qty: number; proceeds: Amount; cost: Amount; gain: Amount }[];
  proceeds: Amount;
  cost: Amount;
  gain: Amount;
  cgt: { before: Amount; after: Amount };
  exit_tax: { before: Amount; after: Amount };
  extra: Amount;
}

export interface SharePrices {
  enabled: boolean;
  fetched?: string;
  prices: Record<string, { eur: string; symbol: string }>;
  missed: string[];
}

export interface FileViewResult {
  file: { hash: string; name: string };
  header: string[];
  rows: string[][];
  total_rows: number;
  note?: string;
  records: TaxRecord[];
  trades: Trade[];
}

export interface LivePrices {
  enabled: boolean;
  fetched?: string;
  prices: Record<string, string>;
}

export interface Edit {
  record_id: string;
  from: string;
  to: string;
  at: string;
  suggested_by?: string;
  reason?: string;
}

export interface ModelStatus {
  enabled: boolean;
  provider?: string;
  endpoint?: string;
  name?: string;
  key_env?: string;
  resolved_endpoint?: string;
  llama_found: boolean;
  llama_models: string[];
  decision_models: string[];
  sort_name?: string;
  read_name?: string;
  text_name?: string;
  pdf_reader: boolean;
  local: boolean;
  blocked?: string;
}

export interface Prompt {
  system: string;
  user: string;
  rows: number;
  redacted: number;
  sha256?: string;
}

export interface Destination {
  provider: string;
  model: string;
  endpoint: string;
  local: boolean;
  blocked?: string;
}

export interface KindRun extends Destination {
  year: number;
  unknown: number;
  prompt: Prompt | null;
  sent: boolean;
  queued: { id: string; kind: string; reason: string }[] | null;
  kept: string[] | null;
  unsure: number;
  dropped: string[] | null;
  invalid?: string;
}

export interface ReviewView {
  rows: { edit: Edit; record: TaxRecord }[];
  unknown: number;
  model: ModelStatus;
}

export interface Deadline {
  date: string;
  tax_year: number;
  kind: string;
  id: string;
  title: string;
  detail: string;
  source?: string;
  past: boolean;
}

export interface Calendar {
  as_of: string;
  deadlines: Deadline[];
}

export interface ChecksResult {
  year: number;
  as_of: string;
  accounts: { name: string; records: number; first: string; last: string; active_months: number; span_months: number; checked: boolean; reason?: string }[];
  findings: { id: string; check: string; account: string; message: string; refs: string[] }[];
}

export interface DocumentsResult {
  year: number;
  as_of: string;
  items: { institution: string; document: string; why: string; status: "covered" | "gaps" | "unchecked" | "get"; detail?: string }[];
  notice: string;
}

export interface WhatIfResult {
  year: number;
  date: string;
  asset: string;
  class: string;
  regime: "cgt" | "exit_tax";
  qty: number;
  held: number;
  proceeds: Amount;
  cost: Amount;
  gain: Amount;
  lots: { trade_id: string; date: string; qty: number; cost: Amount }[];
  restricted_loss: Amount;
  tax_before: Amount;
  tax_after: Amount;
  extra: Amount;
  due: string;
  due_source: string;
  tax_free_qty?: number;
  notes: string[];
  rules: string[];
  notice: string;
}

export interface SheetLine {
  form: string;
  line: string;
  text: string;
  amount?: Amount;
  count?: number;
  status: "enter" | "check";
  options: string[];
  note?: string;
  figures: string[];
  refs: string[];
  source: string;
}

export interface FilingSheet {
  year: number;
  form_year: number;
  forms: string[];
  form_sources: Record<string, string>;
  lines: SheetLine[];
  notes: string[];
  notice: string;
}

export interface ProfileInfo {
  name: string;
  institution: string;
  verified: boolean;
  custom: boolean;
  headers: string[];
  notes: string;
}

export interface FileInfo {
  hash: string;
  name: string;
  profile: string;
  imported_at: string;
  records: number;
  trades: number;
}

export interface ImportInfo {
  profiles: ProfileInfo[];
  files: FileInfo[];
  model: ModelStatus;
}

export interface ImportResult {
  file: string;
  ok: boolean;
  duplicate: boolean;
  profile?: string;
  records: number;
  trades: number;
  verified: boolean;
  warnings: string[];
  message: string;
}

export interface Extraction extends Destination {
  text: boolean;
  total_pages: number;
  file: string;
  pages: number;
  image_bytes: number;
  prompt: Prompt | null;
  skipped: string[];
  sent: boolean;
  institution?: string;
  currency?: string;
  rows: { page: number; date: string; description: string; amount: Amount }[];
  row_problems: string[];
  problems: string[];
  warnings: string[];
  ok: boolean;
  csv?: string;
  csv_name?: string;
  invalid?: string;
}

export interface MappingInfo {
  name: string;
  signature: string;
  created_at: string;
  institution: string;
  problem?: string;
}

export interface MappingTest {
  ok: boolean;
  mapping: string;
  file: string;
  rows: number;
  records: number;
  skipped: number;
  row_errors: { row: number; message: string }[] | null;
  problems: string[] | null;
  warnings: string[] | null;
  preview: TaxRecord[] | null;
}

export interface Suggestion extends Destination {
  file: string;
  prompt: Prompt | null;
  sent: boolean;
  spec?: string;
  invalid?: string;
  test?: MappingTest;
  next_steps?: string;
}

export interface FormatsResult {
  spec: string;
  sample_name: string;
  test?: MappingTest;
  suggestion?: Suggestion;
  saved: boolean;
  error?: string;
}

export interface FXStatus {
  loaded: boolean;
  sha256?: string;
  source?: string;
  fetched?: string;
  first?: string;
  last?: string;
  non_eur_trades: number;
  missing_rates: number;
  non_eur_payments: number;
  missing_payment_rates: number;
  currencies: string[];
  url: string;
}

export interface SettingsView {
  settings: { paye: boolean; marginal_rate_bps: number; rate_band?: string; income_years?: Record<string, { paye_income_cents?: number; rate?: string }>; rewards_income?: string; model: ModelStatus };
  institutions: { name: string; value: string; assume_dirt: boolean }[];
  dividend_insts: { name: string; value: string; from?: Record<string, string> }[];
  exit_rate: string;
  law_rates: RuleValue[];
  treaty_countries: string[];
  paye_income: string;
  model: ModelStatus;
  fx: FXStatus;
}

export interface Value {
  id: string;
  kind: string;
  added_at: string;
  removed_at?: string;
  summary: string;
}

export interface ReliefLine {
  kind: string;
  label: string;
  claimed: Amount;
  allowed: Amount;
  rate_bps: number;
  saving: Amount;
  form12: string;
  form11: string;
  detail: string[];
  entries: string[];
  rules: string[];
}

export interface ReliefClaim {
  id: string;
  year: number;
  kind: string;
  description: string;
  amount: string;
  receipts: { name: string; sha256: string; bytes: number }[];
}

export interface Reliefs {
  year: number;
  claim_by: string;
  expired: boolean;
  lines: ReliefLine[];
  total: Amount;
  flags: Flag[];
  rules: RuleValue[];
  notice: string;
  claims: ReliefClaim[];
  kinds: string[];
  years: number[];
}
