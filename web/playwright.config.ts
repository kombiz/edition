import { defineConfig, devices } from "@playwright/test";

const port = process.env.PLAYWRIGHT_PORT ?? "4173";
const localURL = `http://127.0.0.1:${port}`;
const baseURL = process.env.PLAYWRIGHT_BASE_URL ?? localURL;
// A live URL may hold a real session: keep failure screenshots only.
// Staging-verify and fixture CI reached by URL set PLAYWRIGHT_FULL_ARTIFACTS=1.
const live =
  !!process.env.PLAYWRIGHT_BASE_URL &&
  process.env.PLAYWRIGHT_FULL_ARTIFACTS !== "1";

export default defineConfig({
  testDir: "./tests/e2e",
  testMatch: "**/*.spec.ts",
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: [
    ["list"],
    ["html", { outputFolder: "playwright-report", open: "never" }],
  ],
  use: {
    baseURL,
    trace: live ? "off" : "retain-on-failure",
    screenshot: "only-on-failure",
    video: live ? "off" : "retain-on-failure",
  },
  projects: [
    {
      // Full suite and smoke at 1280x800.
      name: "chromium-1280x800",
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1280, height: 800 },
        launchOptions: { args: ["--disable-dev-shm-usage"] },
      },
    },
    {
      // Smoke only at 390x844.
      name: "chromium-390x844-smoke",
      grep: /@smoke/,
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 390, height: 844 },
        launchOptions: { args: ["--disable-dev-shm-usage"] },
      },
    },
  ],
  webServer: process.env.PLAYWRIGHT_BASE_URL
    ? undefined
    : {
        command: `node ./scripts/e2e-server.mjs`,
        env: {
          ...process.env,
          PLAYWRIGHT_PORT: port,
        },
        url: `${localURL}/api/health`,
        reuseExistingServer: !process.env.CI,
        timeout: 120_000,
      },
});
