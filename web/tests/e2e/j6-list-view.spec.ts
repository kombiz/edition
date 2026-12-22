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
