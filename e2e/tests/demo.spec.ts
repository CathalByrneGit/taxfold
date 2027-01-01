import { expect, test, type Page } from "@playwright/test";
import { fileURLToPath } from "node:url";

const START = "/taxfold/demo/";
const BANNER = "Demo: an invented person's 2026, as seen on 1 December 2026. Nothing is uploaded or saved. Not tax advice.";
const UNAVAILABLE = "This isn't available in the browser demo. Install taxfold to use it.";
const SAMPLE = fileURLToPath(new URL("../../internal/demo/files/sample-bunq.csv", import.meta.url));

// open loads the demo (allowing for the download) and waits for the app.
async function open(page: Page, hash = "") {
  await page.goto(START + hash);
  await expect(page.getByText(BANNER)).toBeVisible({ timeout: 120_000 });
  await expect(page.locator("main")).toBeVisible();
}

const sidebar = (page: Page) => page.getByRole("navigation").first();

// appPaths are the sidebar's pages as "/plan?year=2026".
async function appPaths(page: Page): Promise<string[]> {
  const hrefs = await sidebar(page).locator("a").evaluateAll((as) => as.map((a) => a.getAttribute("href") ?? ""));
  return hrefs.filter((h) => h.startsWith("/"));
}

test("opens on the 2026 Checklist with the banner", async ({ page }) => {
  await open(page);
  await expect(page.getByText("€174.90").first()).toBeVisible();
  await expect(page.getByText(BANNER)).toBeVisible();
  await expect(page.getByRole("button", { name: "Start again" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Install taxfold" })).toHaveAttribute("href", /github\.com\/CathalByrneGit\/taxfold#install/i);
});

test("a figure shows the trades and rules behind it", async ({ page }) => {
  await open(page);
  await page.getByText("€174.90").first().click();
  await expect(page.getByText("EXAMPLE CORP").first()).toBeVisible();
  await expect(page.getByText(/33%/).first()).toBeVisible();
});

test("Review holds one queued change and Apply all clears it", async ({ page }) => {
  await open(page, "#/review?year=2026");
  await expect(sidebar(page).getByText("Review (1)")).toBeVisible();
  await page.getByRole("button", { name: /Apply all/ }).click();
  await expect(sidebar(page).getByText("Review (1)")).toHaveCount(0);
});

test("a what-if sale gives a result and leaves the Checklist alone", async ({ page }) => {
  await open(page, "#/plan?year=2026");
  await page.getByRole("button", { name: /Add a holding/ }).click();
  await page.keyboard.type("EXAMPLE");
  await page.getByRole("option", { name: /EXAMPLE CORP/ }).first().click();
  await page.getByPlaceholder("price").fill("60");
  await page.getByRole("radio", { name: "All" }).click();
  await expect(page.getByText(/more tax|No extra tax/).first()).toBeVisible();
  await page.goto(START + "#/?year=2026");
  await expect(page.getByText("€174.90").first()).toBeVisible();
});

test("Explore runs a query and survives an endless one", async ({ page }) => {
  await open(page, "#/explore?year=2026");
  await page.getByText("Query", { exact: true }).first().click();
  const box = page.getByLabel("SQL query").first();
  await box.fill("SELECT COUNT(*) AS n FROM payments");
  await page.getByRole("button", { name: "Run" }).first().click();
  await expect(page.getByText(/^1 row\b/).first()).toBeVisible();
  await box.fill("WITH RECURSIVE r(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM r) SELECT COUNT(*) FROM r");
  await page.getByRole("button", { name: "Run" }).first().click();
  await expect(page.getByText(/took longer than 5s and was stopped/).first()).toBeVisible({ timeout: 30_000 });
  await page.goto(START + "#/?year=2026");
  await expect(page.getByText("€174.90").first()).toBeVisible();
});

test("importing the sample bunq file raises untaxed interest to €123.21; reload undoes it", async ({ page }) => {
  await open(page, "#/import?year=2026");
  await page.locator('input[type="file"]').first().setInputFiles(SAMPLE);
  await page.getByRole("button", { name: "Import", exact: true }).click();
  await expect(page.getByText(/bunq, 3 records, 0 trades/)).toBeVisible();
  await page.goto(START + "#/?year=2026");
  await expect(page.getByText("€123.21").first()).toBeVisible();
  await page.reload();
  await expect(page.getByText(BANNER)).toBeVisible({ timeout: 120_000 });
  await expect(page.getByText("€123.21")).toHaveCount(0);
  await expect(page.getByText("€120.00").first()).toBeVisible();
});

test("the calendar and the evidence pack download", async ({ page }) => {
  await open(page, "#/deadlines?year=2026");
  const [ics] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: /Download calendar/ }).click()]);
  expect(ics.suggestedFilename()).toMatch(/\.ics$/);
  await page.goto(START + "#/?year=2026");
  const [zip] = await Promise.all([page.waitForEvent("download"), page.getByRole("link", { name: /Download evidence pack/ }).click()]);
  expect(zip.suggestedFilename()).toMatch(/taxfold-evidence-2026\.zip$/);
});

test("Ask says it is not available in the demo", async ({ page }) => {
  await open(page, "#/ask?year=2026");
  await page.getByRole("textbox").first().fill("How much CGT do I owe?");
  await page.keyboard.press("Enter");
  await expect(page.getByText(UNAVAILABLE).first()).toBeVisible();
});

test("every sidebar page opens without an error", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(String(e)));
  await open(page);
  const paths = await appPaths(page);
  expect(paths.length).toBeGreaterThan(10);
  for (const p of paths) {
    await page.goto(START + "#" + p);
    await expect(page.locator("main")).toBeVisible();
    await page.waitForTimeout(300);
    await expect(page.getByText("taxfold could not load")).toHaveCount(0);
    if (!p.startsWith("/ask")) await expect(page.getByText(UNAVAILABLE)).toHaveCount(0);
  }
  expect(errors).toEqual([]);
});

test("reload on Plan returns to Plan", async ({ page }) => {
  await open(page, "#/plan?year=2026");
  await page.reload();
  await expect(page.getByText(BANNER)).toBeVisible({ timeout: 120_000 });
  await expect(page).toHaveURL(/#\/plan\?year=2026$/);
  await expect(page.locator("strong.title")).toContainText("Plan");
});

test("after loading, nothing touches the network", async ({ page, context }) => {
  await open(page);
  const seen: string[] = [];
  context.on("request", (r) => seen.push(`${r.method()} ${r.url()}`));
  // Control: the listener does see a request the page makes on purpose.
  await page.evaluate(() => fetch("./sample-bunq.csv").then((r) => r.text()));
  expect(seen.filter((s) => /sample-bunq\.csv/.test(s))).toHaveLength(1);
  const pressed: string[] = [];
  const press = async (p: string, name: RegExp) => {
    for (const b of await page.getByRole("button", { name }).all()) {
      if (await b.isEnabled()) {
        pressed.push(`${p}: ${(await b.innerText()).trim()}`);
        await b.click({ timeout: 2000 }).catch(() => {});
      }
    }
  };
  // The buttons that reach for prices, exchange rates and a model.
  const reach = /Refresh|Fetch|Update|Turn on|Save|Download encrypted backup|Find|Check|Read|Send|Suggest|Look up/i;
  for (const p of await appPaths(page)) {
    await page.goto(START + "#" + p);
    await page.waitForTimeout(300);
    if (p.startsWith("/settings")) {
      await page.locator('input[type="password"]').first().fill("a passphrase of 12+ characters").catch(() => {});
      await page.getByRole("switch", { name: /Use AI/ }).click({ timeout: 2000 }).catch(() => {});
      await page.getByLabel("Use AI").click({ timeout: 2000, force: true }).catch(() => {});
    }
    await press(p, reach);
    await page.waitForTimeout(200);
  }
  console.log("pressed:", pressed.join(" | "));
  expect(pressed.length).toBeGreaterThan(0);
  expect(seen.filter((s) => !/sample-bunq\.csv/.test(s))).toEqual([]);
});

test("a failed download says so and offers Try again", async ({ page }) => {
  await page.route("**/taxfold.wasm.bin*", (route) => route.abort());
  await page.goto(START);
  await expect(page.getByText("The demo could not start. It needs an up-to-date browser and a working connection.")).toBeVisible({ timeout: 60_000 });
  await expect(page.getByRole("button", { name: "Try again" })).toBeVisible();
});

test("on a phone the banner, the menu and the page are all usable", async ({ browser }) => {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, hasTouch: true });
  const page = await context.newPage();
  await open(page);
  await expect(page.getByText(BANNER)).toBeVisible();
  // The page itself is readable: the Checklist fills the width and its figure shows.
  await expect(page.getByText("€174.90").first()).toBeVisible();
  const main = await page.locator("main").boundingBox();
  expect(main?.width ?? 0).toBeGreaterThan(300);
  // The page does not scroll sideways.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  const menu = page.getByRole("button", { name: "Open navigation" });
  await expect(menu).toBeVisible();
  const banner = await page.getByText(BANNER).boundingBox();
  const m = await menu.boundingBox();
  // The menu button must not sit under the banner, and must sit above the page.
  expect(banner && m && m.y >= banner.y + banner.height - 1).toBeTruthy();
  expect(m && main && m.y + m.height <= main.y + 1).toBeTruthy();
  await menu.tap();
  await expect(page.getByRole("dialog", { name: "Navigation" })).toBeVisible();
  await expect(page.getByRole("dialog", { name: "Navigation" }).getByRole("link", { name: "Plan" })).toBeVisible();
  await context.close();
});
