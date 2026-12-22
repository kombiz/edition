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
