import { expect, test } from "@playwright/test";

test("J14 — Search and read intaked documents @smoke", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Top Stories" })).toBeVisible();

  await expect(page.getByTestId("scope-all")).not.toHaveText(/ 0$/);
  const unreadBefore = (await page.getByTestId("scope-all").textContent())!;
  await page.keyboard.press("g");
  await page.keyboard.press("s");

  const section = page.getByRole("region", { name: "Search intaked" });
  await expect(section).toBeVisible();

  // Source picker loads non-Edition sources and hides Edition itself.
  const sourceSelect = section.getByLabel("Intaked source");
  await expect(sourceSelect.getByRole("option", { name: "notes (12)" })).toBeAttached();
  await expect(sourceSelect.getByRole("option", { name: /edition/i })).toHaveCount(0);

  // Search across all sources: Edition's own copy stays hidden.
  await section.getByRole("searchbox", { name: "Search intaked documents" }).fill("battery");
  await section.getByRole("button", { name: "Search" }).click();
  await expect(section.getByRole("button", { name: /Grid battery field notes/ })).toBeVisible();
  await expect(section.getByRole("button", { name: /Coastal power grid overview/ })).toBeVisible();
  await expect(section.getByText("Edition sent story copy")).toHaveCount(0);

  // Narrow by source and open a document to read it inside Edition.
  await sourceSelect.selectOption("notes");
  await section.getByRole("button", { name: "Search" }).click();
  await expect(section.getByRole("button", { name: /Grid battery field notes/ })).toBeVisible();
  await expect(section.getByRole("button", { name: /Coastal power grid overview/ })).toHaveCount(0);

  await section.getByRole("button", { name: /Grid battery field notes/ }).click();
  const doc = section.getByTestId("intaked-document");
  await expect(doc).toBeVisible();
  await expect(doc).toContainText("Full field notes from the coastal battery trial.");
  await expect(doc).toContainText("Overnight reserve stayed steady across three cold nights.");
  await expect(doc.getByRole("link", { name: "Open in intaked" })).toHaveAttribute("href", /\/flow\/doc\/intaked-note-1$/);

  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  if (process.env.EDITION_E2E_RELEASE_SCREENSHOTS === "1") {
    await page.screenshot({ path: test.info().outputPath(`intaked-search-${page.viewportSize()!.width}.png`) });
  }

  // Searching and reading intaked leaves All Unread untouched.
  await expect(page.getByTestId("scope-all")).toHaveText(unreadBefore);
});
