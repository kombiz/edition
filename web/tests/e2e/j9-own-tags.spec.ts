import { expect, test } from "@playwright/test";
import { openPagingReports } from "./paging-reports";

test("J9 — Tag a story yourself and find it again @smoke", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture tags");
  const phone = page.viewportSize()!.width < 768;
  // Both screen sizes share one fixture, so each uses its own story and tag.
  const headline = phone ? "Paging report 21" : "Paging report 20";
  const typed = phone ? "Weekend phone" : "Weekend desk";
  const tag = phone ? "weekend-phone" : "weekend-desk";
  await page.addInitScript(() => localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" })));
  await openPagingReports(page);
  await page.getByRole("button", { name: headline, exact: true }).click();
  const story = page.locator("li.edition-story-open");
  await story.getByRole("button", { name: "+ Tag" }).click();
  await story.getByLabel("Add your tag").fill(typed);
  await page.keyboard.press("Enter");
  await expect(story.getByRole("button", { name: tag, exact: true })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`own-tags-add-${page.viewportSize()!.width}.png`) });
  }

  // My tags opens every story with it, read or not.
  const openLibrary = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Library" }).click();
  };
  const openSaved = async () => {
    if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Saved" }).click();
    else await page.getByTestId("scope-saved").click();
  };
  await page.reload();
  await openLibrary();
  const mine = page.getByRole("region", { name: "My tags" }).getByRole("button", { name: new RegExp(`^${tag}`) });
  await expect(mine).toHaveText(new RegExp(`${tag}\\s*1`));
  await mine.click();
  await expect(page.getByRole("button", { name: `Clear tag filter: ${tag}` })).toBeVisible();
  await expect(page.getByTestId("stream-list").getByRole("heading")).toHaveText([headline]);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`own-tags-list-${page.viewportSize()!.width}.png`) });
  }

  // Choosing the open tag again keeps its stories on the page.
  await openLibrary();
  await mine.click();
  await expect(page.getByTestId("stream-list").getByRole("heading")).toHaveText([headline]);

  // The usual way back to unread stories works from here.
  if (phone) await page.getByRole("navigation", { name: "Mobile navigation" }).getByRole("button", { name: "Unread" }).click();
  else await page.getByTestId("scope-all").click();
  await expect(page.getByRole("button", { name: `Clear tag filter: ${tag}` })).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "All Unread" }).filter({ visible: true })).toBeVisible();
  await openLibrary();
  await mine.click();

  // Deleting a page you saved by URL takes its tags with it, without a reload.
  const shown = (name: string) =>
    page.getByRole("region", { name: "My tags" }).getByRole("button", { name: new RegExp(`^${name}\\s*\\d`) });
  const closeLibrary = async () => {
    if (phone) await page.getByRole("button", { name: "Close sidebar" }).click({ position: { x: 380, y: 400 } });
  };
  await openSaved();
  await page.getByLabel("Save URL").fill(`https://fixture.invalid/${tag}`);
  await page.getByRole("region", { name: "Save a URL" }).getByRole("button", { name: "Save", exact: true }).click();
  const saved = page.getByTestId("stream-list").getByRole("listitem").filter({ hasText: tag });
  await saved.getByRole("heading").getByRole("button").click();
  await story.getByRole("button", { name: "+ Tag" }).click();
  for (const name of [tag, `${tag}-page`]) {
    await story.getByLabel("Add your tag").fill(name);
    await page.keyboard.press("Enter");
    await expect(story.getByRole("button", { name, exact: true })).toBeVisible();
  }
  await openLibrary();
  await expect(shown(tag)).toHaveText(new RegExp(`${tag}\\s*2`));
  await expect(shown(`${tag}-page`)).toHaveText(/1$/);
  await closeLibrary();
  await story.getByRole("button", { name: "Delete", exact: true }).click();
  await story.getByRole("button", { name: "Confirm delete" }).click();
  await expect(saved).toHaveCount(0);
  await openLibrary();
  await expect(shown(tag)).toHaveText(new RegExp(`${tag}\\s*1`));
  await expect(shown(`${tag}-page`)).toHaveCount(0);
  await shown(tag).click();

  // Removing the last use takes the tag off the list, and leaves the fixture clean.
  await page.getByRole("button", { name: headline, exact: true }).click();
  await story.getByRole("button", { name: "+ Tag" }).click();
  await story.getByRole("button", { name: `Remove your tag: ${tag}` }).click();
  await expect(story.getByRole("button", { name: tag, exact: true })).toHaveCount(0);
  await openLibrary();
  await expect(mine).toHaveCount(0);
});
