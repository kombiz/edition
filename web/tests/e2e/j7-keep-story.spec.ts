import { expect, test } from "@playwright/test";

test("J7 — Save an article and see what was kept", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture saved state");
  // List marks nothing read while scrolling, so other journeys keep their stories.
  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  await page.keyboard.press("g");
  await page.keyboard.press("a");
  const headline = "Paging report 1";
  const story = page.locator('li[data-focus-key^="item-"]', {
    has: page.getByRole("heading", { name: headline, exact: true }),
  });
  await story.getByRole("button", { name: headline, exact: true }).click();
  const kept = page.getByTestId("saved-text-kept");
  await expect(kept).toHaveCount(0);

  const saved = page.waitForResponse((response) => response.url().endsWith("/save"));
  await story.getByRole("button", { name: "Save", exact: true }).first().click();
  expect((await saved).ok()).toBe(true);
  await expect(kept).toHaveText("Link only");

  // The fixture's page can never be fetched. Edition says so and offers a retry.
  await expect(async () => {
    await page.reload();
    await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
    await page.keyboard.press("g");
    await page.keyboard.press("s");
    await story.getByRole("button", { name: headline, exact: true }).click({ timeout: 2000 });
    await expect(page.getByTestId("extraction-status-banner")).toBeVisible({ timeout: 1000 });
  }).toPass({ timeout: 15_000 });
  await expect(page.getByRole("button", { name: "Refetch readable copy" })).toBeVisible();
  await page.screenshot({ path: test.info().outputPath(`kept-text-${page.viewportSize()!.width}.png`) });

  const unsaved = page.waitForResponse((response) => response.url().endsWith("/save"));
  await page.getByRole("button", { name: /^(Saved|Unsave)$/ }).last().click();
  expect((await unsaved).ok()).toBe(true);
});
