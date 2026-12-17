// Where in the app a warning can be dealt with, from the warning's ID.

export interface Fix {
  label: string;
  href: string;
}

export function fixesFor(flag: { id: string; refs?: string[] }, year: number): Fix[] {
  const to = (label: string, path: string, params: Record<string, string> = {}): Fix => ({
    label,
    href: `${path}?${new URLSearchParams({ year: String(year), ...params })}`,
  });
  const settings = (label: string, focus: string) => to(label, "/settings", { focus });
  const value = (label: string, focus: string) => to(label, "/values", { focus });
  const income = (label: string, focus: string) => to(label, "/income", { focus });
  const ref = flag.refs?.[0];
  const trade = (label: string) => to(label, "/records", ref ? { tab: "trades", trade: ref } : { tab: "trades" });
  const is = (...prefixes: string[]) => prefixes.some((p) => flag.id === p || flag.id.startsWith(p + "."));

  if (is("dividends.check-origin")) return [to("Check your dividends", "/records", { in: String(year), kind: "dividend_foreign" })];
  if (is("settings.marginal-rate", "reliefs.marginal-unknown")) return [income("Set your tax rate", "marginal")];
  if (is("settings.paye-income")) return [income("Enter your gross pay", "paye-income")];
  if (is("dirt-unknown")) return [settings("Answer in Settings", "dirt")];
  if (is("dividends.wht-unknown", "dividends.wht-no-rate", "dividends.wht-uncredited")) return [settings("Answer in Settings", "wht")];
  if (is("fx.missing", "non-eur")) return [settings("Get exchange rates", "fx")];
  if (is("records.unknown-income")) return [to("Classify them", "/review")];
  if (is("crypto.rewards")) return [value("Add a coin price", "price"), income("Decide if they're income", "rewards")];
  if (is("usc-prsi.no-rates")) return [value("Add the year's rates", "rates")];
  if (is("usc-prsi.no-prsi")) return [value("Add the year's rates", "rates")];
  if (is("savings.estimated")) return [value("See savings accounts", "savings")];
  if (is("cgt.reorg")) return [value("Enter the values", "reorg")];
  if (is("cgt.unmatched", "fund.unmatched")) return [trade("See the sale"), to("Import the missing purchase", "/import")];
  if (is("cgt.action")) return [trade("See it in your trades"), to("Import a trades file", "/import")];
  if (is("cgt.4week", "cgt.4week-crypto", "cgt.4week-release")) return [trade("See the trades")];
  if (is("cgt.split", "cgt.rename", "cgt.close-empty", "shares.zero-cost", "fund.deemed.upcoming")) return [trade("See it in your trades")];
  return [];
}
