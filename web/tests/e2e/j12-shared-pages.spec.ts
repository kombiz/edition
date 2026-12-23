import { expect, test } from "@playwright/test";

test("J12 — Read what you shared from your phone", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Adds a feed to the fixture");
  const address = `http://127.0.0.1:${Number(new URL(baseURL!).port) + 1}/shares.xml?token=fixture&run=${Date.now()}`;
  const results = page.getByTestId("stream-list");
  const shared = results.getByRole("heading", { name: "Museum tries a night tour" });
  const alreadyRead = results.getByRole("heading", { name: "Electric ferries on the island route" });
  const settings = page.getByRole("dialog", { name: "Settings" });
  const feedsSection = page.getByRole("button", { name: "Feeds", exact: true });
  const shot = async (name: string) => {
    if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
      await page.screenshot({ path: test.info().outputPath(`shared-pages-${name}.png`) });
    }
  };

  await page.goto("/");
  await feedsSection.click();
  await page.getByTestId("sidebar").getByRole("button", { name: "Add feed" }).click();
  await settings.getByRole("textbox", { name: "Feed or site URL" }).fill(address);
  await settings.getByRole("button", { name: "Find feeds" }).click();
  await settings.getByRole("button", { name: "Subscribe to For Edition" }).click();
  await expect(settings.getByText("Subscribed!")).toBeVisible();

  try {
    // The new page waits in Unread, once. The page read earlier stays out of it.
    await expect(async () => {
      await page.goto("/");
      await page.getByTestId("scope-all").click();
      await expect(shared).toHaveCount(1, { timeout: 2_000 });
    }).toPass();
    await expect(alreadyRead).toHaveCount(0);
    await shot("unread");

    // Both are in the feed itself.
    await feedsSection.click();
    await page.getByTestId("sidebar").getByRole("button", { name: /^For Edition/ }).click();
    await expect(shared).toHaveCount(1);
    await expect(alreadyRead).toHaveCount(1);
    await shot("feed");
  } finally {
    // Unsubscribing leaves the fixture clean. The buttons show on hover.
    await page.goto("/");
    await feedsSection.click();
    await page.getByTestId("sidebar").getByRole("button", { name: "Add feed" }).click();
    await settings.getByRole("listitem").filter({ hasText: "For Edition" }).hover();
    await settings.getByRole("button", { name: "Unsubscribe For Edition", exact: true }).click();
    await settings.getByRole("button", { name: "Confirm unsubscribe For Edition" }).click();
    await expect(settings.getByRole("button", { name: "Unsubscribe For Edition", exact: true })).toHaveCount(0);
  }
});
