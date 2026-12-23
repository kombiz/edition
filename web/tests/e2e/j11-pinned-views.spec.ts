import { expect, test } from "@playwright/test";

test("J11 — Pin a view and come back to it @smoke", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture pins");
  const width = page.viewportSize()!.width;
  const phone = width < 768;
  // Both screen sizes share one fixture, so each pins its own order.
  const pinName = phone ? "ai-safety Unread" : "ai-safety Unread, newest";
  const grouped = "Grid battery deployments accelerate as pack costs fall";
  const single = "County to test batteries at two substations";
  const results = page.getByTestId("stream-list");
  const pinButton = page.getByRole("button", { name: "Pin this view" });
  const openLibrary = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Library" }).click();
  };
  const shot = async (name: string) => {
    if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
      await page.screenshot({ path: test.info().outputPath(`pinned-views-${name}-${width}.png`) });
    }
  };
  const openUnread = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Unread" }).click();
    else await page.getByTestId("scope-all").click();
  };
  const expectView = async () => {
    await expect(page.getByRole("button", { name: "Clear tag filter: ai-safety" })).toBeVisible();
    await expect(results.getByRole("heading")).toHaveCount(2);
    // The second story has a narrower tag, so the reason names that one.
    for (const [headline, reason, line] of [
      [grouped, "Matches AI tag ai-safety", "Utilities are adding record four-hour battery storage"],
      [single, "Matches AI tag ai-safety-lawsuit", "A county will test batteries at two substations."],
    ]) {
      const row = results.getByRole("listitem").filter({ has: page.getByRole("heading", { name: headline }) });
      await expect(row.getByText(reason, { exact: true }).filter({ visible: true })).toHaveCount(1);
      await expect(row.getByText(line)).toBeVisible();
    }
  };

  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  await page.goto("/");
  await openUnread();
  await page.getByRole("button", { name: grouped, exact: true }).click();
  await page.locator("li.edition-story-open").getByRole("button", { name: "ai-safety", exact: true }).click();
  if (!phone) await page.getByTestId("desktop-header").getByRole("button", { name: /^Chrono/ }).click();
  await expectView();
  await expect(pinButton).toHaveAttribute("aria-pressed", "false");
  await pinButton.click();
  await expect(pinButton).toHaveAttribute("aria-pressed", "true");
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  await shot("list");
  if (!phone) {
    // On a tablet the reason must leave room for the headline.
    await page.setViewportSize({ width: 768, height: 800 });
    await expect(results.getByText("Matches AI tag ai-safety-lawsuit", { exact: true }).filter({ visible: true })).toHaveCount(1);
    const headline = results.getByRole("heading", { name: single });
    expect((await headline.boundingBox())!.width).toBeGreaterThan(200);
    await shot("tablet");
    await page.setViewportSize({ width, height: 800 });
  }

  // It is still there on another visit, with the same subject, filter and order.
  await page.reload();
  await openLibrary();
  const pin = page.getByRole("region", { name: "Pinned" }).getByRole("button", { name: pinName, exact: true });
  await expect(pin).toBeVisible();
  // The phone sidebar slides in.
  await expect.poll(async () => (await page.getByTestId("sidebar").boundingBox())!.x).toBe(0);
  await shot("sidebar");
  await pin.click();
  await expectView();
  await expect(pinButton).toHaveAttribute("aria-pressed", "true");

  // Removing the pin takes it off the list, and leaves the fixture clean.
  await pinButton.click();
  await expect(pinButton).toHaveAttribute("aria-pressed", "false");
  await openLibrary();
  await expect(pin).toHaveCount(0);
});
