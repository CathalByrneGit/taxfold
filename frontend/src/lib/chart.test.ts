import { expect, test } from "bun:test";
import { axes, cell, label, points, problem, slices, type QueryResult } from "./chart";

const r: QueryResult = {
  columns: ["month", "n", "total_cents"],
  rows: [["2026-02", 2, 4310], ["2026-03", 1, 6120]],
  truncated: false,
};

test("picks the money column for y", () => {
  expect(axes(r)).toEqual({ x: "month", y: "total_cents" });
  expect(axes(r, "nope", "n")).toEqual({ x: "month", y: "n" });
});

test("cents are shown as euro", () => {
  expect(cell("total_cents", 4310)).toBe("€43.10");
  expect(cell("n", 2)).toBe("2");
});

test("points", () => {
  expect(points(r, "month", "n")).toEqual([{ label: "2026-02", value: 2 }, { label: "2026-03", value: 1 }]);
});

test("small slices become Other and the total is kept", () => {
  const ps = [9, 8, 7, 6, 5, 4, 3].map((v) => ({ label: String(v), value: v }));
  const s = slices(ps);
  expect(s).toHaveLength(6);
  expect(s.at(-1)).toEqual({ label: "Other", value: 7 });
});

test("no donut of negative values", () => {
  expect(problem("donut", [{ label: "a", value: -1 }])).toContain("below zero");
  expect(problem("bar", [{ label: "a", value: -1 }])).toBe("");
});

test("money columns say euro, not cents", () => {
  expect(label("value_cents")).toBe("value (€)");
  expect(label("SUM_value_cents")).toBe("SUM value (€)");
  expect(label("asset_name")).toBe("asset_name");
});
