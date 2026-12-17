import { describe, expect, test } from "bun:test";
import { fixesFor } from "./fixes";

describe("fixesFor", () => {
  const cases: [string, string[] | undefined, string[]][] = [
    ["settings.marginal-rate", undefined, ["/settings?year=2026&focus=marginal"]],
    ["settings.paye-income", undefined, ["/settings?year=2026&focus=paye-income"]],
    ["dirt-unknown.revolut", undefined, ["/settings?year=2026&focus=dirt"]],
    ["dividends.check-origin", undefined, ["/records?year=2026&in=2026&kind=dividend_foreign"]],
    ["crypto.rewards.2026", undefined, ["/values?year=2026&focus=price", "/settings?year=2026&focus=rewards"]],
    ["cgt.4week-crypto.abc-1", ["abc-1"], ["/records?year=2026&tab=trades&trade=abc-1"]],
    ["cgt.action.abc-2", ["abc-2"], ["/records?year=2026&tab=trades&trade=abc-2", "/import?year=2026"]],
    ["prsi.not-paye", undefined, []],
    ["cgt.actionable-nonsense", undefined, []],
  ];
  for (const [id, refs, want] of cases) {
    test(id, () => expect(fixesFor({ id, refs }, 2026).map((f) => f.href)).toEqual(want));
  }
});
