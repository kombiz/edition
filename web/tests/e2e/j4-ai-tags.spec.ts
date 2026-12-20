import { expect, test } from "@playwright/test";

test("J4 — Find more stories with an AI tag @smoke", async ({ page }) => {
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page
      .getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Unread" })
      .click();
  } else {
    await page.getByRole("button", { name: /^All Unread/i }).first().click();
  }

  const article = page.getByRole("heading", {
    name: "County to test batteries at two substations",
  });
  const cluster = page.getByRole("heading", {
    name: "Grid battery deployments accelerate as pack costs fall",
  });
  await expect(article).toBeVisible();
  await expect(cluster).toBeVisible();
  await page.getByRole("button", { name: "grid-storage", exact: true }).click();
  const clear = page.getByRole("button", { name: "Clear tag filter: grid-storage" });
  await expect(clear).toBeVisible();
  await expect(article).toBeVisible();
  await expect(cluster).toHaveCount(0);

  await clear.click();
  await expect(cluster).toBeVisible();
  await expect(clear).toHaveCount(0);
});
