import { expect, test } from "@playwright/test";

test("J1 — Read the Front Page Top Stories @smoke", async ({ page }) => {
  await page.goto("/");

  const blurb = page.getByTestId("front-page-blurb");
  await expect(blurb).toBeVisible();
  await expect(
    blurb.getByRole("heading", { level: 2, name: "Top Stories" }),
  ).toBeVisible();
  await expect(blurb).toContainText("Grid Storage Surge");

  const topicCard = page.getByTestId("front-page-topic-card").first();
  await expect(topicCard).toContainText("Technology");
  await topicCard.getByRole("button", { name: /Open topic/ }).click();

  await expect(
    page.getByRole("heading", {
      name: "Grid battery deployments accelerate as pack costs fall",
    }),
  ).toBeVisible();
});
