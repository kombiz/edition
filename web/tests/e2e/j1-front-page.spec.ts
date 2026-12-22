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

  await expect(page.getByRole("button", { name: "Follow topic: Technology" })).toHaveAttribute("aria-pressed", "true");

  const width = page.viewportSize()?.width ?? 1280;
  const screenshots = process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1";
  if (screenshots) {
    await page.screenshot({ path: test.info().outputPath(`subject-topic-${width}.png`) });
  }
  if (width < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Edition" }).click();
  } else {
    await page.getByRole("navigation", { name: "Scopes" })
      .getByRole("button", { name: "Front Page" }).click();
  }

  const followed = page.getByRole("region", { name: "Updates you follow" });
  const matchedStory = followed.getByRole("button", { name: /County to test batteries at two substations/ });
  await expect(matchedStory).toHaveCount(1);
  await expect(matchedStory).toContainText("New in Technology · grid-storage");
  const trackedStory = followed.getByRole("button", { name: /Regional battery pilots publish first results/ });
  await expect(trackedStory).toContainText("1 new source · 1 new discussion post");
  if (screenshots) {
    await followed.scrollIntoViewIfNeeded();
    await page.screenshot({ path: test.info().outputPath(`followed-updates-${width}.png`) });
  }

  const briefingToggle = followed.getByRole("button", { name: "Weekly briefing" });
  await briefingToggle.click();
  const briefing = followed.getByRole("region", { name: "Weekly briefing" });
  await expect(briefing.getByRole("heading", { name: "Technology" })).toBeVisible();
  await expect(briefing.getByText("Regional battery pilots publish first results")).toBeVisible();
  await expect(briefing.getByText("County to test batteries at two substations")).toHaveCount(1);
  await expect(briefing.getByText("Also in grid-storage")).toBeVisible();
  await expect(briefing.getByRole("link", { name: "Source · Ars Technica" }).first())
    .toHaveAttribute("href", /^https:\/\/fixture\.invalid\/ars\//);
  await expect(briefing.getByRole("link", { name: /Discussion · gridwatcher/ }).first())
    .toHaveAttribute("href", /bsky\.app/);
  if (screenshots) {
    await briefing.scrollIntoViewIfNeeded();
    await page.screenshot({ path: test.info().outputPath(`weekly-briefing-${width}.png`) });
  }
  await briefingToggle.click();

  await trackedStory.click();
  const connections = page.getByRole("region", { name: "Connections" }).filter({
    has: page.getByRole("button", { name: /^Connections/, expanded: true }),
  });
  const toggle = connections.getByRole("button", { name: /^Connections/ });
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  const firstSource = connections.getByRole("list").first().getByRole("listitem").first();
  await expect(firstSource).toContainText("Battery pilot completes its first reliability test");
  await expect(firstSource).toContainText("New");
  await expect(connections.getByRole("button", { name: "Mark updates seen" })).toBeVisible();
  if (screenshots) {
    await page.screenshot({ path: test.info().outputPath(`followed-connections-${width}.png`) });
  }

  if (width < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Edition" }).click();
  } else {
    await page.getByRole("navigation", { name: "Scopes" })
      .getByRole("button", { name: "Front Page" }).click();
  }
  await matchedStory.click();
  await expect(page.getByRole("heading", { name: "County to test batteries at two substations" }))
    .toBeVisible();
});
