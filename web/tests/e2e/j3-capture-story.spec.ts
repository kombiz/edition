import { expect, test } from "@playwright/test";

test("J3 — Capture a story dossier and copy Markdown", async ({ page }) => {
  await page.goto("/");

  await page.getByRole("button", { name: /^All Unread/i }).first().click();
  await expect(
    page.getByRole("heading", {
      name: "Grid battery deployments accelerate as pack costs fall",
    }),
  ).toBeVisible();

  const captureToggle = page
    .getByRole("button", {
      name: "Capture story, articles, and social reactions",
    })
    .first();
  await captureToggle.click();

  const panel = page.getByTestId("story-capture-panel");
  await expect(panel).toBeVisible();

  await panel
    .getByRole("button", {
      name: "Track live dossier (Markdown + Karakeep)",
    })
    .click();

  await expect(
    page.getByRole("button", { name: "Captured story dossier options" }).first(),
  ).toBeVisible();

  // Reload and confirm tracked state persisted in SQLite.
  await page.reload();
  await page.getByRole("button", { name: /^All Unread/i }).first().click();

  const capturedToggle = page
    .getByRole("button", { name: "Captured story dossier options" })
    .first();
  await expect(capturedToggle).toBeVisible();
  await capturedToggle.click();

  const reloadedPanel = page.getByTestId("story-capture-panel");
  await reloadedPanel.getByRole("button", { name: "Copy Markdown" }).click();

  await expect(
    reloadedPanel.getByRole("button", {
      name: /Copied Markdown|Downloaded MD/,
    }),
  ).toBeVisible();

  // Stop tracking, so journeys that run later find the fixture unchanged.
  await reloadedPanel.getByRole("button", { name: /^Tracking live.*Stop$/ }).click();
  await expect(page.getByRole("button", { name: "Captured story dossier options" })).toHaveCount(0);
});
