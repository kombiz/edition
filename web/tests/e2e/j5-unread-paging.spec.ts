import { expect, test } from "@playwright/test";

// Scrolling here marks most of the fixture read. Put it back, so the journeys
// that run after this one still find a long unread list.
const readIDs = new Set<number>();
test.beforeEach(({ page }) => {
  readIDs.clear();
  page.on("request", (request) => {
    const id = /\/api\/articles\/(\d+)\/read$/.exec(new URL(request.url()).pathname)?.[1];
    if (id) readIDs.add(Number(id));
  });
});
test.afterEach(async ({ page, request }) => {
  if (readIDs.size === 0) return;
  await page.close();
  const restored = await request.post("/api/articles/read-bulk", {
    data: { article_ids: [...readIDs], is_read: false },
  });
  expect(restored.ok()).toBe(true);
});

test("J5 — Keep reading across a page boundary", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture read state");
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Library" }).click();
  }
  await page.getByRole("button", { name: "Feeds", exact: true }).click();
  await page.getByRole("button", { name: /^Paging reports/ }).click();

  // Feeds open on All. Wait for the unread page before triggering auto-read.
  const unread = page.waitForResponse((response) => {
    const url = new URL(response.url());
    return url.pathname === "/api/stream" && url.searchParams.get("scope") === "feed" &&
      url.searchParams.get("filter") === "unread";
  });
  await page.getByRole("group", { name: /read filter/i })
    .getByRole("button", { name: "Unread" }).click();
  expect((await unread).ok()).toBe(true);
  const reports = page.getByRole("heading", { name: /^Paging report \d+$/ });
  await expect(reports).toHaveCount(50);
  const read = page.waitForResponse((response) =>
    /\/api\/articles\/\d+\/read$/.test(new URL(response.url()).pathname) &&
    response.request().method() === "POST",
  );
  await reports.nth(10).scrollIntoViewIfNeeded();
  expect((await read).ok()).toBe(true);

  await page.getByTestId("stream-load-more-sentinel").scrollIntoViewIfNeeded();
  await expect(reports).toHaveText(
    Array.from({ length: 55 }, (_, i) => `Paging report ${i + 1}`),
  );
  await reports.nth(50).evaluate((row) => row.scrollIntoView({ block: "center" }));
  await expect(reports.nth(49)).toBeInViewport();
  await expect(reports.nth(50)).toBeInViewport();
});
