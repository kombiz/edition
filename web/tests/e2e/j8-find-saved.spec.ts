import { expect, test } from "@playwright/test";

test("J8 — Find a saved article by what you remember @smoke", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Needs the fixture's saved article");
  const phone = page.viewportSize()!.width < 768;
  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  await page.keyboard.press("g");
  await page.keyboard.press("s");
  if (phone) await page.getByRole("button", { name: "Search", exact: true }).click();
  const box = page.getByRole("searchbox", { name: phone ? "Search stories" : "Search", exact: true });
  const results = page.getByTestId("stream-list").getByRole("heading");

  // The source, the author and your own note, each with a word from the text.
  for (const words of ["harbor electric", "raman spring", "lake crossing boats"]) {
    await box.fill(words);
    await expect(results).toHaveText(["Island route tries electric ferries"]);
    await box.fill("nothing matches this");
    await expect(results).toHaveCount(0);
    await expect(page.getByText("No saved articles match this search.")).toBeVisible();
  }
  await expect(page.getByTestId("comment-match")).toHaveCount(0);

  // A comment on the story, with a word from the article. The result says why.
  await box.fill("ferries gulls");
  await expect(results).toHaveText(["Island route tries electric ferries"]);
  await expect(page.getByTestId("comment-match")).toHaveText(
    "Comment by @dockside.bsky.social: The night crossings were so quiet you could hear the gulls.",
  );
  await expect(page.getByRole("link", { name: "Comment by @dockside.bsky.social" }))
    .toHaveAttribute("href", "https://bsky.app/profile/dockside.bsky.social/post/1");
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`saved-search-${page.viewportSize()!.width}.png`) });
  }

  // One tag filters the saved articles and the story copies together.
  await box.fill("");
  const copies = page.getByRole("region", { name: "Story copies" });
  await expect(copies.getByRole("button", { name: /Museum extends/ })).toBeVisible();
  await copies.getByRole("button", { name: /ferry charging pier/ }).click();
  await copies.getByRole("button", { name: "ferries", exact: true }).click();
  await expect(copies.getByRole("button", { name: /Museum extends/ })).toHaveCount(0);
  await expect(copies.getByRole("button", { name: /ferry charging pier/ })).toBeVisible();
  await expect(results).toHaveText(["Island route tries electric ferries"]);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`saved-search-tag-${page.viewportSize()!.width}.png`) });
  }
  await page.getByRole("button", { name: "Clear tag filter: ferries" }).click();
  await expect(copies.getByRole("button", { name: /Museum extends/ })).toBeVisible();
});
