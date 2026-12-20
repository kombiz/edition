import { expect, test } from "@playwright/test";

test("J5 — Follow a story through Connections", async ({ page }) => {
  await page.goto("/");
  await page.getByRole("button", { name: /^All Unread/i }).first().click();

  const connections = page.getByRole("region", { name: "Connections", exact: true }).filter({
    has: page.getByRole("button", { name: /Connections.*2 articles/i }),
  });
  const toggle = connections.getByRole("button", { name: /^Connections/i });
  const coverage = connections.getByRole("region", { name: "Previous coverage" });
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(coverage).toHaveCount(0);

  const coverageResponse = page.waitForResponse((response) =>
    /\/api\/clusters\/\d+\/previous-coverage$/.test(new URL(response.url()).pathname),
  );
  await toggle.click();
  expect((await coverageResponse).ok()).toBe(true);
  await expect(toggle).toHaveAttribute("aria-expanded", "true");
  await expect(connections.getByText("Utilities expand grid battery storage ahead of summer peak")).toBeVisible();
  await expect(connections.getByRole("region", { name: "Links between sources" }).getByRole("link", {
    name: "Grid-scale battery costs fall 18 percent as deployments accelerate",
  })).toBeVisible();
  await expect(connections.getByText("Grid Watcher", { exact: true })).toBeVisible();
  await expect(coverage.getByRole("link", { name: "Grid operators start regional battery pilots" })).toBeVisible();

  await toggle.click();
  await expect(toggle).toHaveAttribute("aria-expanded", "false");
  await expect(coverage).toHaveCount(0);
});
