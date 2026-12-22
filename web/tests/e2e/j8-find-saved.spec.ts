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
  }
});
