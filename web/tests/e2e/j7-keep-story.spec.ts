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

test("J7 — Find a story copy by words from a reaction", async ({ page, context, request, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture story copies");
  const { items } = await (await request.get("/api/stream?scope=all")).json();
  const cluster = items.find((item: { kind: string }) => item.kind === "cluster");
  const saved = await request.post(`/api/stories/cluster/${cluster.id}/copies`);
  expect(saved.status()).toBe(201);
  // The same story again gives the same copy.
  expect((await request.post(`/api/stories/cluster/${cluster.id}/copies`)).status()).toBe(200);

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  await page.keyboard.press("g");
  await page.keyboard.press("s");
  const copies = page.getByRole("region", { name: "Story copies" });
  await expect(copies.getByRole("button", { name: /Grid battery deployments/ })).toBeVisible();

  await page.keyboard.press("/");
  await page.keyboard.type("finally clearing faster");
  const found = page.getByRole("region", { name: "Found in story copies" });
  await expect(found.getByText(/Reaction by @gridwatcher/)).toBeVisible();
  await found.getByRole("button", { name: /Grid battery deployments/ }).click();
  const copy = page.getByTestId("story-copy");
  await expect(copy.getByText("Utility interconnection queues are finally clearing faster for four-hour battery projects.")).toBeVisible();
  await expect(copy.getByText(/Article text/)).toHaveCount(2);
  await copy.getByRole("button", { name: "Check for changes" }).click();
  await expect(copy.getByText("Nothing new since this copy.")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  await page.screenshot({ path: test.info().outputPath(`story-copy-${page.viewportSize()!.width}.png`), fullPage: true });

  // A copy opened before can be read without a network.
  await page.evaluate(() => navigator.serviceWorker.ready);
  const openCopy = async () => {
    await page.reload();
    await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
    await page.keyboard.press("g");
    await page.keyboard.press("s");
    await copies.getByRole("button", { name: /Grid battery deployments/ }).click();
    await expect(copy.getByText(/finally clearing faster/)).toBeVisible();
  };
  await openCopy();
  await context.setOffline(true);
  await openCopy();
  await expect(copy.getByRole("button", { name: "Delete copy" })).toBeDisabled();
  await context.setOffline(false);
  await openCopy();

  await copy.getByRole("button", { name: "Delete copy" }).click();
  await copy.getByRole("button", { name: "Delete this copy for good" }).click();
  await expect(copies).toHaveCount(0);
});
