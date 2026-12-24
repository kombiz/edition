import { expect, test } from "@playwright/test";

test("J13 — Know when stories cannot be kept offline @smoke", async ({ page, context, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes the browser's storage limit");
  const width = page.viewportSize()!.width;
  const phone = width < 768;
  const notice = page.getByTestId("storage-notice");
  const library = page.getByTestId("sidebar-sync-status");
  const openLibrary = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Library" }).click();
  };
  const openUnread = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Unread" }).click();
    else await page.getByTestId("scope-all").click();
  };

  // The browser has no room for this site. Zero would mean no limit.
  const browser = await context.newCDPSession(page);
  const origin = new URL(baseURL!).origin;
  await browser.send("Storage.overrideQuotaForOrigin", { origin, quotaSize: 1 });
  await page.goto("/");
  await expect(notice).toHaveText(/Stories can’t be kept for offline reading in this browser/);
  await expect(library).toContainText("Not kept offline");

  // Reading online still works, and there is one notice however many writes fail.
  await openUnread();
  await expect(page.getByTestId("stream-list").getByRole("heading").first()).toBeVisible();
  await expect(notice).toHaveCount(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`storage-notice-${width}.png`) });
  }

  // With room again, the next sync keeps the stories and the notice goes away.
  await browser.send("Storage.overrideQuotaForOrigin", { origin });
  await openLibrary();
  await page.getByRole("button", { name: "Sync offline library" }).click();
  await expect(library).toContainText(/\d+ offline/);
  await expect(notice).toHaveCount(0);
});
