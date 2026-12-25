import { expect, test } from "@playwright/test";
import { openPagingReports } from "./paging-reports";

test("J10 — Send a story copy to intaked @smoke", async ({ page, baseURL }, testInfo) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture story copies");
  const phone = page.viewportSize()!.width < 768;
  // Both screen sizes and retries share one fixture, so each uses its own story.
  const headline = `Paging report ${(phone ? 23 : 22) + testInfo.retry * 2}`;
  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  const openSaved = async () => {
    await page.reload();
    await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
    await page.keyboard.press("g");
    await page.keyboard.press("s");
  };
  const screenshot = async (name: string) => {
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
      await page.screenshot({ path: test.info().outputPath(`${name}-${page.viewportSize()!.width}.png`) });
    }
  };

  // Automatic sending starts off and says who can read what is sent.
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  await page.getByTestId(phone ? "mobile-header-row" : "desktop-header").getByRole("button", { name: "Settings" }).click();
  await page.getByRole("tab", { name: "Capture" }).click();
  const autoSend = page.getByRole("switch", { name: "Send stories you track to intaked" });
  await expect(autoSend).toBeEnabled();
  await expect(autoSend).toHaveAttribute("aria-checked", "false");
  await expect(page.getByText(/Anyone on your tailnet can read what is sent/)).toBeVisible();
  await screenshot("intaked-auto-send");
  await page.keyboard.press("Escape");

  // Saving a copy sends nothing. It offers to.
  await openPagingReports(page);
  await page.getByRole("button", { name: headline, exact: true }).click();
  await page.locator("li.edition-story-open").getByRole("button", { name: /^Captur/ }).click();
  const capture = page.getByTestId("story-capture-panel");
  await capture.getByRole("button", { name: "Save story copy" }).click();
  await expect(capture.getByText(/^Copy saved:/)).toBeVisible();
  await expect(capture.getByText(/Sent to intaked|Not sent/)).toHaveCount(0);

  // The fixture refuses each copy once.
  await capture.getByRole("button", { name: "Send to intaked" }).click();
  await expect(capture.getByText("Not sent. Intaked didn’t accept this copy (HTTP 422).")).toBeVisible();
  await screenshot("intaked-not-sent");

  // The copy in Saved remembers that, and can try again.
  await openSaved();
  const copies = page.getByRole("region", { name: "Story copies" });
  const copy = page.getByTestId("story-copy");
  await copies.getByRole("button", { name: headline }).click();
  await copy.getByRole("button", { name: "Try again" }).click();
  await expect(copy.getByText("Sent to intaked.")).toBeVisible();
  await expect(copy.getByRole("link", { name: "Open it there" })).toHaveAttribute("href", /\/flow\/doc\/fixture-document$/);
  await screenshot("intaked-sent");

  await openSaved();
  await copies.getByRole("button", { name: headline }).click();
  await expect(copy.getByText("Sent to intaked.")).toBeVisible();
  await expect(copy.getByRole("button", { name: "Send to intaked" })).toHaveCount(0);

  // Delete the first copy and save a fresh one: Edition remembers the document
  // in intaked and updates it in place instead of creating a second document.
  await copy.getByRole("button", { name: "Delete copy" }).click();
  await copy.getByRole("button", { name: "Delete this copy for good" }).click();
  await expect(copies.getByRole("button", { name: headline })).toHaveCount(0);

  await openPagingReports(page);
  await page.getByRole("button", { name: headline, exact: true }).click();
  await page.locator("li.edition-story-open").getByRole("button", { name: /^Captur/ }).click();
  await capture.getByRole("button", { name: "Save story copy" }).click();
  await expect(capture.getByText("An older copy is in intaked.")).toBeVisible();
  await expect(capture.getByRole("link", { name: "Open it there" })).toHaveAttribute("href", /\/flow\/doc\/fixture-document$/);

  await capture.getByRole("button", { name: "Update in intaked" }).click();
  await expect(capture.getByText("Not updated. Intaked didn’t accept this copy (HTTP 422).")).toBeVisible();
  await expect(capture.getByRole("link", { name: "Open it there" })).toHaveAttribute("href", /\/flow\/doc\/fixture-document$/);

  await capture.getByRole("button", { name: "Try again" }).click();
  await expect(capture.getByText("Updated in intaked.")).toBeVisible();
  await expect(capture.getByRole("link", { name: "Open it there" })).toHaveAttribute("href", /\/flow\/doc\/fixture-document$/);
  await screenshot("intaked-updated");

  // Removing asks first, keeps the link when intaked fails, and clears it once
  // intaked confirms removal.
  await capture.getByRole("button", { name: "Remove from intaked" }).click();
  await capture.getByRole("button", { name: "Keep it" }).click();
  await capture.getByRole("button", { name: "Remove from intaked" }).click();
  await capture.getByRole("button", { name: "Remove from intaked for good" }).click();
  await expect(capture.getByText("Not removed. Intaked didn’t remove this copy (HTTP 422).")).toBeVisible();
  await expect(capture.getByRole("link", { name: "Open it there" })).toHaveAttribute("href", /\/flow\/doc\/fixture-document$/);

  await capture.getByRole("button", { name: "Remove from intaked" }).click();
  await capture.getByRole("button", { name: "Remove from intaked for good" }).click();
  await expect(capture.getByText("Removed from intaked.")).toBeVisible();
  await expect(capture.getByRole("link", { name: "Open it there" })).toHaveCount(0);
  await expect(capture.getByRole("button", { name: "Send to intaked" })).toBeVisible();
  await screenshot("intaked-removed");

  // Reloading Saved confirms the link is gone, then delete the copy cleanly.
  await openSaved();
  await copies.getByRole("button", { name: headline }).click();
  await expect(copy.getByRole("button", { name: "Send to intaked" })).toBeVisible();
  await expect(copy.getByText(/Sent to intaked|Updated in intaked/)).toHaveCount(0);
  await copy.getByRole("button", { name: "Delete copy" }).click();
  await copy.getByRole("button", { name: "Delete this copy for good" }).click();
  await expect(copies.getByRole("button", { name: headline })).toHaveCount(0);
});
