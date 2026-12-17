// Turns a query result into what a chart can draw. No drawing here, so it can
// be tested; see components/QueryCard.svelte.
import { money } from "./api";

export interface QueryResult {
  columns: string[];
  rows: (string | number | null)[][];
  truncated: boolean;
}

export type ChartType = "table" | "bar" | "line" | "donut";

export interface Point {
  label: string;
  value: number;
}

export function cell(column: string, v: string | number | null): string {
  if (v === null) return "";
  if (typeof v === "number" && column.endsWith("_cents")) return money({ Minor: Math.round(v), Currency: "EUR" });
  return String(v);
}

/** A column's heading: money columns are in cents in the query but shown in euro, so the name says so. */
export function label(column: string): string {
  return column.includes("_cents") ? column.replace(/_cents$/, "").replace(/_+/g, " ").trim() + " (€)" : column;
}

export function numericColumns(r: QueryResult): string[] {
  return r.columns.filter((_, i) => r.rows.length > 0 && r.rows.every((row) => row[i] === null || typeof row[i] === "number"));
}

/** Sensible axes: what was asked for if it exists, else the first label column and the last numeric one. */
export function axes(r: QueryResult, x = "", y = ""): { x: string; y: string } {
  const nums = numericColumns(r);
  const yy = nums.includes(y) ? y : (nums.filter((c) => c.endsWith("_cents")).at(-1) ?? nums.at(-1) ?? "");
  const xx = r.columns.includes(x) && x !== yy ? x : (r.columns.find((c) => c !== yy) ?? "");
  return { x: xx, y: yy };
}

export function points(r: QueryResult, x: string, y: string): Point[] {
  const xi = r.columns.indexOf(x);
  const yi = r.columns.indexOf(y);
  if (xi < 0 || yi < 0) return [];
  return r.rows.filter((row) => typeof row[yi] === "number").map((row) => ({ label: cell(x, row[xi] ?? null) || "(blank)", value: row[yi] as number }));
}

/** Pie slices: largest first, at most `max`, the rest summed as Other so the whole stays whole. */
export function slices(ps: Point[], max = 6): Point[] {
  const sorted = ps.filter((p) => p.value !== 0).sort((a, b) => b.value - a.value);
  if (sorted.length <= max) return sorted;
  const rest = sorted.slice(max - 1).reduce((s, p) => s + p.value, 0);
  return [...sorted.slice(0, max - 1), { label: "Other", value: rest }];
}

/** Why this chart can't be drawn, or "" if it can. */
export function problem(type: ChartType, ps: Point[]): string {
  if (type === "table") return "";
  if (ps.length === 0) return "A chart needs at least one row with a number in it.";
  if (type === "line" && ps.length < 2) return "A line needs at least two points.";
  if (type === "donut" && ps.some((p) => p.value < 0)) return "Some values are below zero, so they aren't shares of a whole. Try a bar chart.";
  if (type === "donut" && ps.every((p) => p.value === 0)) return "Every value is zero.";
  return "";
}
