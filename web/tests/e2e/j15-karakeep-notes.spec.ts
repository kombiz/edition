import { expect, test } from "@playwright/test";

test("J15 — See your Karakeep notes beside a page @smoke", async ({ page, baseURL }) => {
  // Notes are private, so this never runs against a live reader.
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Reads fixture notes");
  const width = page.viewportSize()!.width;
  const list = page.getByTestId("stream-list");
  const openPage = async (title: string) => {
    await page.keyboard.press("g");
    await page.keyboard.press("t");
    const switcher = page.getByRole("dialog", { name: "Quick switcher" });
    await switcher.getByLabel("Search topics and feeds").fill("Karakeep");
    await switcher.getByRole("option", { name: "Karakeep reading list" }).click();
    const story = list.locator("li", { has: page.getByRole("heading", { name: title }) });
    await story.getByRole("button", { name: width < 768 ? "Open story" : /^Full article/ }).click();
  };
  const shot = async (name: string) => {
    if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
      await page.screenshot({ path: test.info().outputPath(`karakeep-notes-${name}-${width}.png`) });
    }
  };

  // Load twice, so the service worker is in charge of requests.
  await page.goto("/");
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  expect(await page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true);

  await openPage("Rooftop gardens cool the old market");
  const notes = page.getByRole("region", { name: "From Karakeep" });
  await expect(notes).toContainText("Ask the co-op if our roof could carry this.");
  // Not Karakeep's AI tag, and not the tags Edition adds to followed stories.
  await expect(notes.getByRole("list", { name: "Karakeep tags" }).getByRole("listitem")).toHaveText(["Roof Ideas"]);
  // In the order of the page.
  const highlights = notes.getByRole("list", { name: "Karakeep highlights" }).getByRole("listitem");
  await expect(highlights).toHaveText([
    "Beds of thyme and sedum",
    /The hall below stays four degrees cooler in July\.\s*Find the source for this\./,
  ]);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  await notes.scrollIntoViewIfNeeded();
  await shot("page");

  // Nothing of it is kept in the browser's caches.
  const cached = await page.evaluate(async () => {
    const urls: string[] = [];
    for (const name of await caches.keys()) {
      for (const entry of await (await caches.open(name)).keys()) urls.push(new URL(entry.url).pathname);
    }
    return urls;
  });
  expect(cached).toContain("/api/features");
  expect(cached.filter((path) => path.includes("karakeep"))).toEqual([]);

  // When Karakeep fails, the page can still be read.
  await openPage("Night buses return to the hill towns");
  await expect(page.getByText("Your Karakeep notes couldn’t be loaded.")).toBeVisible();
  await expect(page.getByRole("article").getByText("Two night buses will serve the hill towns again from March.")).toBeVisible();
  await shot("unavailable");
});
