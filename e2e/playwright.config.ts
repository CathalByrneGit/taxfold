import { defineConfig } from "@playwright/test";

// The demo is served by a plain static file server from .demo-root, under the
// same sub-path GitHub Pages uses (/taxfold/demo/), so the sub-path is really
// tested. Python's server does not compress, so the program arrives as the
// gzipped file it is. Locally the installed Chrome is used; CI installs
// Chromium with `bunx playwright install --with-deps chromium`.
export default defineConfig({
  testDir: "tests",
  timeout: 180_000,
  expect: { timeout: 20_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [["list"]],
  use: {
    baseURL: "http://127.0.0.1:8398",
    channel: process.env.CI ? undefined : "chrome",
    headless: true,
    acceptDownloads: true,
  },
  webServer: {
    command: "python3 -m http.server 8398 --bind 127.0.0.1 --directory .demo-root",
    url: "http://127.0.0.1:8398/taxfold/demo/",
    reuseExistingServer: !process.env.CI,
    timeout: 30_000,
  },
});
