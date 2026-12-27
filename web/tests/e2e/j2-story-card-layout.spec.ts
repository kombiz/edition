import { expect, test } from "@playwright/test";

test("J2 — Scan a story card without action-bar clipping @smoke", async ({
  page,
}) => {
  await page.goto("/");

  const viewportWidth = page.viewportSize()?.width ?? 1280;

  // Navigate to All Unread (desktop sidebar or mobile tab bar).
  if (viewportWidth < 768) {
    await page
      .getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Unread" })
      .click();
  } else {
    await page.getByRole("button", { name: /^All Unread/i }).first().click();
  }

  await expect(
    page.getByRole("heading", {
      name: "Grid battery deployments accelerate as pack costs fall",
    }),
  ).toBeVisible();

  // Check page-level horizontal overflow.
  const overflow = await page.evaluate(() => ({
    scrollWidth: document.documentElement.scrollWidth,
    innerWidth: window.innerWidth,
  }));
  expect(overflow.scrollWidth).toBeLessThanOrEqual(overflow.innerWidth + 1);

  // Check every visible button in the cluster action bar stays within the viewport.
  const actionBar = page
    .getByRole("group", { name: "Cluster actions" })
    .first();
  await expect(actionBar).toBeVisible();

  const buttons = actionBar.getByRole("button");
  const count = await buttons.count();
  expect(count).toBeGreaterThanOrEqual(4);

  let visibleCount = 0;
  for (let i = 0; i < count; i += 1) {
    const btn = buttons.nth(i);
    if (!(await btn.isVisible())) continue;
    visibleCount += 1;
    const box = await btn.boundingBox();
    expect(box).not.toBeNull();
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(viewportWidth + 1);
  }
  expect(visibleCount).toBeGreaterThanOrEqual(4);

  // On desktop/tablet (>=640px), the mobile-only Tune button stays hidden (#3 regression guard).
  if (viewportWidth >= 640) {
    await expect(
      actionBar.getByRole("button", { name: "Tune relevance" }),
    ).toBeHidden();
    await expect(
      actionBar.getByRole("button", { name: "Less like this" }),
    ).toBeVisible();
  }

  // Open Connections and verify the same card has all four kinds of context.
  const contextToggle = page
    .getByRole("button", { name: /^Connections.*2 articles/i })
    .first();
  await expect(contextToggle).toHaveAttribute("aria-expanded", "false");
  const tray = page.getByTestId("story-context-tray").first();
  await expect(tray).toHaveCount(0);

  const coverageResponse = page.waitForResponse((response) =>
    /\/api\/clusters\/\d+\/previous-coverage$/.test(new URL(response.url()).pathname),
  );
  await contextToggle.click();
  expect((await coverageResponse).ok()).toBe(true);
  await expect(contextToggle).toHaveAttribute("aria-expanded", "true");
  await expect(tray).toContainText(
    "Utilities expand grid battery storage ahead of summer peak",
  );
  await expect(tray).toContainText("Grid Watcher");
  await expect(tray.getByRole("region", { name: "Links between sources" }).getByRole("link", {
    name: "Grid-scale battery costs fall 18 percent as deployments accelerate",
  })).toBeVisible();
  await expect(tray.getByRole("region", { name: "Previous coverage" }).getByRole("link", {
    name: "Grid operators start regional battery pilots",
  })).toBeVisible();

  await contextToggle.click();
  await expect(contextToggle).toHaveAttribute("aria-expanded", "false");
  await expect(tray).toHaveCount(0);

  // J3 can track the grid cluster while this test runs. The county story stays untracked.
  const untracked = page.getByRole("heading", { name: "County to test batteries at two substations" });
  await expect(untracked).toBeVisible();
  if (viewportWidth < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Library" }).click();
  }
  await page.getByRole("button", { name: "Tracked Stories", exact: true }).click();
  const trackedHeadline = page.getByRole("heading", { name: "Regional battery pilots publish first results" });
  await expect(trackedHeadline).toBeVisible();
  await expect(untracked).toHaveCount(0);
  const trackedCard = page.getByRole("listitem").filter({ has: trackedHeadline });
  await expect(trackedCard.getByText("1 new source · 1 new discussion post", { exact: true })).toBeVisible();
  await trackedCard.getByRole("button", { name: /^Connections/ }).click();
  const trackedTray = trackedCard.getByTestId("story-context-tray");
  await expect(trackedTray.getByRole("button", { name: "Mark updates seen" })).toBeVisible();
  const firstSource = trackedTray.getByRole("list").first().getByRole("listitem").first();
  await expect(firstSource).toContainText("Battery pilot completes its first reliability test");
  await expect(firstSource).toContainText("New");
  await expect(trackedTray.getByRole("listitem").filter({ hasText: "Grid Watcher" }))
    .toContainText("New");

  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await trackedHeadline.scrollIntoViewIfNeeded();
    await page.screenshot({ path: test.info().outputPath(`tracked-stories-${viewportWidth}.png`) });
  }
});
