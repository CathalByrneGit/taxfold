import { describe, expect, test } from "bun:test";
import { money, qty, ruleValue } from "./api";

describe("formatting", () => {
  test("money uses integer minor units", () => {
    expect(money({ Minor: 123456, Currency: "EUR" })).toBe("€1,234.56");
    expect(money({ Minor: -5, Currency: "EUR" })).toBe("−€0.05");
    expect(money({ Minor: 1200, Currency: "USD" })).toBe("USD 12.00");
    expect(money(null)).toBe("");
  });
  test("qty trims trailing zeros", () => {
    expect(qty(150000000)).toBe("1.5");
    expect(qty(287147)).toBe("0.00287147");
    expect(qty(-100000000)).toBe("−1");
  });
  test("rule values by unit", () => {
    expect(ruleValue({ id: "a", label: "", value: 3300, unit: "bps", source: "" })).toBe("33%");
    expect(ruleValue({ id: "b", label: "", value: 50, unit: "bps", source: "" })).toBe("0.50%");
    expect(ruleValue({ id: "c", label: "", value: 42375, unit: "ppm", source: "" })).toBe("4.2375%");
    expect(ruleValue({ id: "d", label: "", value: 127000, unit: "EUR cents", source: "" })).toBe("€1,270.00");
  });
});
