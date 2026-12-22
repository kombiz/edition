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
  await expect(page.getByRole("button", { name: "Follow tag: grid-storage" })).toHaveAttribute("aria-pressed", "true");
  const clear = page.getByRole("button", { name: "Clear tag filter: grid-storage" });
  await expect(clear).toBeVisible();
  await expect(article).toBeVisible();
  await expect(cluster).toHaveCount(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    const width = page.viewportSize()?.width ?? 1280;
    await page.screenshot({ path: test.info().outputPath(`subject-tag-${width}.png`) });
  }

  await clear.click();
  await expect(cluster).toBeVisible();
  await expect(clear).toHaveCount(0);

  await page.getByRole("button", { name: "ai-safety", exact: true }).click();
  await expect(cluster).toBeVisible();
  await expect(article).toBeVisible();
  await expect(page.getByRole("button", { name: "ai-safety-lawsuit", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "ai-safety-lawsuits", exact: true })).toHaveCount(0);
  await page.getByRole("button", { name: "Clear tag filter: ai-safety" }).click();

  const width = page.viewportSize()?.width ?? 1280;
  if (width < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Library" }).click();
  }
  await page.getByRole("navigation", { name: "Scopes" })
    .getByRole("button", { name: /^Social Links/ }).click();

  const brief = page.getByRole("region", { name: "Social brief" });
  await brief.getByRole("combobox", { name: "Social brief time window" }).selectOption("6h");
  await brief.getByRole("button", { name: "Summarize shared posts" }).click();
  await expect(brief.getByText("Grid Watcher reports faster utility interconnections.")).toBeVisible();
  await expect(brief.getByRole("link", { name: /gridwatcher.*11 reposts/ }))
    .toHaveAttribute("href", "https://bsky.app/profile/gridwatcher.bsky.social/post/1");
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await brief.scrollIntoViewIfNeeded();
    await page.screenshot({ path: test.info().outputPath(`social-brief-${width}.png`) });
  }

  if (width < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Edition" }).click();
    await page.getByRole("button", { name: "Settings", exact: true }).filter({ visible: true }).first().click();
  } else {
    await page.getByRole("button", { name: "Settings", exact: true }).filter({ visible: true }).first().click();
  }
  await page.getByRole("tab", { name: "Tag review" }).click();
  const review = page.getByRole("tabpanel", { name: "Tag review" });
  await expect(review.getByText("Weekly review due")).toBeVisible();
  await expect(review.getByRole("region", { name: "Saved tag rules" }))
    .toContainText("Broader topic ai-safety");
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`tag-review-${width}.png`) });
  }
});
