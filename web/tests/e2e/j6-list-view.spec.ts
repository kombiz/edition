import { expect, test, type Page } from "@playwright/test";

async function openPagingReports(page: Page) {
  await page.goto("/");
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page.getByRole("navigation", { name: "Mobile navigation" })
      .getByRole("button", { name: "Library" }).click();
  }
  await page.getByRole("button", { name: "Feeds", exact: true }).click();
  await page.getByRole("button", { name: /^Paging reports/ }).click();
  await expect(page.getByRole("heading", { name: "Paging report 1", exact: true })).toBeVisible();
}

async function selectLayout(page: Page, name: "List" | "Cards") {
  if ((page.viewportSize()?.width ?? 1280) < 768) {
    await page.getByTestId("mobile-stream-options").click();
    await page.getByTestId("mobile-stream-options-popover").getByRole("button", { name }).click();
  } else {
    await page.getByRole("group", { name: "Layout" }).getByRole("button", { name }).click();
  }
}

test("J6 — Scan a feed in List without losing your place @smoke", async ({ page }) => {
  // Cards mark stories read on scroll. Turn that off so this journey only reads.
  await page.addInitScript(() => {
    if (!localStorage.getItem("edition.uxSettings.v1")) {
      localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ autoMarkReadOnScroll: false, cardView: "full" }));
    }
  });
  await openPagingReports(page);

  await page.getByRole("heading", { name: "Paging report 25", exact: true })
    .evaluate((row) => row.scrollIntoView({ block: "center" }));
  // Follow the story the reader lands on. It differs by screen size.
  const selected = page.locator('li[aria-selected="true"]');
  await expect.poll(async () => Number(await selected.getAttribute("data-focus-index"))).toBeGreaterThan(15);
  const title = await selected.getByRole("heading").innerText();
  const story = page.locator("li", { has: page.getByRole("heading", { name: title, exact: true }) });
  const top = async () => (await story.boundingBox())!.y;
  const start = await top();

  for (const layout of ["List", "Cards"] as const) {
    await selectLayout(page, layout);
    await expect.poll(async () => Math.abs((await top()) - start)).toBeLessThan(2);
    await expect(story).toHaveAttribute("aria-selected", "true");
  }

  await selectLayout(page, "List");
  await page.reload();
  const saved = await page.evaluate(() => JSON.parse(localStorage.getItem("edition.uxSettings.v1") ?? "{}"));
  expect(saved).toMatchObject({ streamLayout: "list", cardView: "full" });
});

test("J6 — Skim List without reading or fetching anything @smoke", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list", autoMarkReadOnScroll: true }));
  });
  await openPagingReports(page);
  const sideEffects: string[] = [];
  page.on("request", (request) => {
    const { pathname } = new URL(request.url());
    if (request.method() !== "GET" || /^\/api\/articles\/\d+$/.test(pathname)) {
      sideEffects.push(`${request.method()} ${pathname}`);
    }
  });

  const width = page.viewportSize()!.width;
  const rows = page.locator(".edition-story-row");
  await expect(rows).toHaveCount(50);
  const height = (await rows.nth(3).boundingBox())!.height;
  expect(height).toBeLessThan(width < 768 ? 80 : 48);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);

  const selected = page.locator('li[aria-selected="true"]');
  for (let press = 0; press < 20; press++) await page.keyboard.press("j");
  await expect(selected).toHaveAttribute("data-focus-index", "20");
  await expect(selected).toBeInViewport({ ratio: 1 });
  await page.keyboard.press("k");
  await expect(selected).toHaveAttribute("data-focus-index", "19");

  // A small scroll keeps the selection. Let the key press scroll lock expire first.
  await page.waitForTimeout(400);
  await page.mouse.move(width / 2, 400);
  await page.mouse.wheel(0, 60);
  await page.waitForTimeout(200);
  await expect(selected).toHaveAttribute("data-focus-index", "19");
  // Scrolling past the selected row moves the selection with the reader.
  await page.mouse.wheel(0, 1200);
  await expect.poll(async () => Number(await selected.getAttribute("data-focus-index"))).toBeGreaterThan(20);

  // So does scrolling back until the row is under the phone tab bar.
  if (width < 768) {
    const tabsTop = (await page.getByTestId("mobile-tab-bar").boundingBox())!.y;
    const hidden = await selected.getAttribute("data-focus-index");
    const row = page.locator(`[data-focus-index="${hidden}"]`);
    await page.mouse.wheel(0, Math.round((await row.boundingBox())!.y - tabsTop - 2));
    await expect(selected).not.toHaveAttribute("data-focus-index", hidden!);
    await expect.poll(async () => (await selected.boundingBox())!.y).toBeLessThan(tabsTop);
  }

  // Auto-read would have fired by now.
  await page.waitForTimeout(500);
  expect(sideEffects).toEqual([]);
});

async function openAllUnreadInList(page: Page) {
  await page.addInitScript(() => {
    localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" }));
  });
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  await page.keyboard.press("g");
  await page.keyboard.press("a");
  await expect(page.locator(".edition-story-row").first()).toBeVisible();
}

async function releaseScreenshot(page: Page, name: string) {
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS !== "1") return;
  await page.screenshot({ path: test.info().outputPath(`list-view-${name}-${page.viewportSize()!.width}.png`) });
}

const groupHeadline = "Grid battery deployments accelerate as pack costs fall";

test("J6 — Open a story in place and return to its row @smoke", async ({ page }) => {
  await openAllUnreadInList(page);
  const writes: string[] = [];
  page.on("request", (request) => {
    if (request.method() !== "GET") writes.push(`${request.method()} ${new URL(request.url()).pathname}`);
  });
  const story = page.locator("li", { has: page.getByRole("heading", { name: groupHeadline }) });
  const before = (await story.boundingBox())!.y;
  await releaseScreenshot(page, "rows");

  // Tap or click opens it. The original sources and discussion are inside.
  await story.getByRole("button", { name: groupHeadline }).click();
  await expect(story.getByRole("button", { name: "Close story" })).toBeVisible();
  await expect(story.getByText("Ars Technica").first()).toBeVisible();
  await expect(story.getByText("@gridwatcher.bsky.social")).toBeVisible();
  // The open story keeps a readable margin inside the list.
  expect((await story.getByRole("heading", { name: groupHeadline }).boundingBox())!.x -
    (await story.boundingBox())!.x).toBeGreaterThanOrEqual(12);
  expect(Math.abs((await story.boundingBox())!.y - before)).toBeLessThan(2);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  await releaseScreenshot(page, "open");

  await page.keyboard.press("Escape");
  await expect(story).toHaveClass(/edition-story-row/);
  await expect(story).toHaveAttribute("aria-selected", "true");
  await expect(story.getByRole("button", { name: groupHeadline })).toBeFocused();
  expect(Math.abs((await story.boundingBox())!.y - before)).toBeLessThan(2);

  // One Enter opens it once, from the keyboard selection too.
  await page.keyboard.press("n");
  await page.keyboard.press("p");
  await page.keyboard.press("Enter");
  await expect(story.getByRole("button", { name: "Close story" })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(story).toHaveClass(/edition-story-row/);

  // After scrolling on, Enter opens the story selected there, not the last one.
  await page.waitForTimeout(400);
  await page.mouse.move(200, 400);
  await page.mouse.wheel(0, 900);
  const selected = page.locator('li[aria-selected="true"]');
  await expect.poll(async () => Number(await selected.getAttribute("data-focus-index"))).toBeGreaterThan(3);
  const next = await selected.getByRole("heading").first().innerText();
  await page.keyboard.press("Enter");
  await expect(page.locator("li.edition-story-open").getByRole("heading").first()).toHaveText(next);
  expect(writes).toEqual([]);
});

test("J6 — A followed story from the Front Page opens in List @smoke", async ({ page }) => {
  await page.addInitScript(() => {
    localStorage.setItem("edition.uxSettings.v1", JSON.stringify({ streamLayout: "list" }));
  });
  await page.goto("/");
  await page.getByRole("region", { name: "Updates you follow" })
    .getByRole("button", { name: /Regional battery pilots publish first results/ }).first().click();
  const story = page.locator("li.edition-story-open");
  await expect(story).toHaveCount(1);
  await expect(story.getByRole("heading", { name: "Regional battery pilots publish first results" })).toBeVisible();
  await expect(story.getByTestId("story-context-toggle")).toHaveAttribute("aria-expanded", "true");
  await expect(story.getByRole("button", { name: "Mark updates seen" })).toBeVisible();
});

test("J6 — List stays List offline @smoke", async ({ page, context }) => {
  await openAllUnreadInList(page);
  await page.evaluate(() => navigator.serviceWorker.ready);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();
  // Wait for the offline library before losing the network.
  await expect(page.getByTestId("sidebar-sync-status")).toContainText(/\d+ offline/);

  await context.setOffline(true);
  await page.reload();
  await expect(page.getByTestId("offline-status-bar")).toContainText("stories ready");
  await page.keyboard.press("g");
  await page.keyboard.press("a");
  const rows = page.locator(".edition-story-row");
  await expect(rows.first()).toBeVisible();

  await page.keyboard.press("Enter");
  await expect(page.locator("li.edition-story-open")).toHaveCount(1);
  await page.keyboard.press("Escape");
  await page.mouse.move(200, 400);
  await page.mouse.wheel(0, 1500);
  await page.waitForTimeout(500);
  // A read made offline would show here as a change waiting to sync.
  await expect(page.getByTestId("offline-status-bar")).toContainText("stories ready");
  await context.setOffline(false);
});

test("J6 — Save one named source of a grouped story", async ({ page, baseURL }) => {
  test.skip(!baseURL || new URL(baseURL).hostname !== "127.0.0.1", "Changes fixture saved state");
  await openAllUnreadInList(page);
  const story = page.locator("li.edition-story-row, li.edition-story-open", {
    has: page.getByRole("heading", { name: groupHeadline }),
  });
  const saves: string[] = [];
  page.on("request", (request) => {
    if (request.url().endsWith("/save")) saves.push(new URL(request.url()).pathname);
  });

  await page.keyboard.press("s");
  await expect(page.getByText("Choose a source to save")).toBeVisible();
  expect(saves).toEqual([]);

  await page.keyboard.press("j");
  const source = story.locator('[data-focus-key="sub-0-1"]');
  await expect(source).toHaveAttribute("aria-selected", "true");
  const saved = page.waitForResponse((response) => response.url().endsWith("/save"));
  await page.keyboard.press("s");
  expect((await saved).ok()).toBe(true);
  await expect(source.getByRole("button", { name: "Unsave" })).toBeVisible();
  await expect(story.locator('[data-focus-key="sub-0-0"]').getByRole("button", { name: "Save", exact: true })).toBeVisible();

  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await expect(story.getByText("Has a saved source")).toBeAttached();
  await page.keyboard.press("g");
  await page.keyboard.press("s");
  // The fixture starts with one saved article. Only the named source joins it.
  await expect(page.locator(".edition-story-row")).toHaveCount(2);
  const savedHeading = page.getByRole("heading", { name: "Grid-scale battery costs fall 18 percent as deployments accelerate" });
  await expect(savedHeading).toBeVisible();

  // Removing it here also leaves the shared fixture as it was. A feed story
  // stays listed until Saved refreshes, with an empty bookmark.
  const savedRow = page.locator(".edition-story-row", { has: savedHeading });
  await savedRow.getByRole("button", { name: /^Remove from saved/ }).click();
  await expect(savedRow.getByRole("button", { name: /^Save:/ })).toBeVisible();
  expect(saves).toHaveLength(2);
});
