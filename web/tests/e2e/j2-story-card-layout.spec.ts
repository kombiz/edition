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

  // Expand the story context drawer and verify both reporting and social voices appear.
  const contextToggle = page
    .getByRole("button", { name: /^(Connections|Articles & social)/i })
    .first();
  await expect(contextToggle).toBeVisible();
  if ((await contextToggle.getAttribute("aria-expanded")) !== "true") {
    await contextToggle.click();
  }
  const tray = page.getByTestId("story-context-tray").first();
  await expect(tray).toContainText(
    "Utilities expand grid battery storage ahead of summer peak",
  );
  await expect(tray).toContainText("Grid Watcher");
});
