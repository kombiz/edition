import { expect, type Page } from "@playwright/test";

/** Opens the feed itself, which lists read stories too. J5 marks many as read. */
export async function openPagingReports(page: Page) {
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Library" }).click();
  }
  await page.getByRole("button", { name: "Feeds", exact: true }).click();
  await page.getByRole("button", { name: /^Paging reports/ }).click();
  await expect(page.getByRole("heading", { name: "Paging report 1", exact: true })).toBeVisible();
}
