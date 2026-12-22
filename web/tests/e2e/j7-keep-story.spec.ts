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

// Each screen size keeps its own story, because both share one fixture.
const phoneStory = {
  headline: "County to test batteries at two substations",
  saved: /^Copy saved: 1 source \(1 with feed text only\), 0 reactions/,
  words: "will test batteries",
  match: /In “County approves a pilot project/,
  passage: "A county will test batteries at two substations.",
};
const desktopStory = {
  headline: "Grid battery deployments accelerate as pack costs fall",
  saved: /^Copy saved: 2 sources, 1 reaction/,
  words: "finally clearing faster",
  match: /Reaction by @gridwatcher/,
  passage: "Utility interconnection queues are finally clearing faster for four-hour battery projects.",
};

test("J7 — Save a story copy and find it by its words @smoke", async ({ page, context, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture story copies");
  const phone = page.viewportSize()!.width < 768;
  const want = phone ? phoneStory : desktopStory;
  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  const openScope = async (key: string) => {
    await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
    await page.keyboard.press("g");
    await page.keyboard.press(key);
  };

  const search = async () => {
    if (phone) {
      await page.getByRole("button", { name: "Search", exact: true }).click();
      await page.getByRole("searchbox", { name: "Search stories" }).fill(want.words);
    } else {
      await page.keyboard.press("/");
      await page.keyboard.type(want.words);
    }
  };

  await page.goto("/");
  await openScope("a");
  await page.getByRole("button", { name: want.headline, exact: true }).click();
  await page.locator("li.edition-story-open").getByRole("button", { name: /^Captur/ }).click();
  const capture = page.getByTestId("story-capture-panel");
  await capture.getByRole("button", { name: "Save story copy" }).click();
  await expect(capture.getByText(want.saved)).toBeVisible();
  await capture.getByRole("button", { name: "Save story copy" }).click();
  await expect(capture.getByText(/^Nothing new since your copy from/)).toBeVisible();

  await page.reload();
  await openScope("s");
  await search();
  const found = page.getByRole("region", { name: "Found in story copies" });
  await expect(found.getByText(want.match)).toBeVisible();
  await found.getByRole("button", { name: want.headline }).click();
  const copy = page.getByTestId("story-copy");
  await expect(copy.getByText(want.passage)).toBeVisible();
  await copy.getByRole("button", { name: "Check for changes" }).click();
  await expect(copy.getByText("Nothing new since this copy.")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`story-copy-${page.viewportSize()!.width}.png`) });
  }

  // A copy opened before can be read without a network.
  await page.evaluate(() => navigator.serviceWorker.ready);
  const copies = page.getByRole("region", { name: "Story copies" });
  const openCopy = async () => {
    await page.reload();
    await openScope("s");
    await copies.getByRole("button", { name: want.headline }).click();
    await expect(copy.getByText("Sources", { exact: false }).first()).toBeVisible();
  };
  await openCopy();
  await context.setOffline(true);
  await openCopy();
  await expect(copy.getByRole("button", { name: "Delete copy" })).toBeDisabled();
  await context.setOffline(false);
  await openCopy();

  await copy.getByRole("button", { name: "Delete copy" }).click();
  await copy.getByRole("button", { name: "Delete this copy for good" }).click();
  await expect(copies.getByRole("button", { name: want.headline })).toHaveCount(0);

  // Deleted means deleted here too: nothing the browser stored brings it back.
  await context.setOffline(true);
  await page.reload();
  await openScope("s");
  await search();
  await expect(page.getByText("These story copies aren’t available offline.")).toBeVisible();
  await expect(found.getByRole("button", { name: want.headline })).toHaveCount(0);
  await context.setOffline(false);
});
