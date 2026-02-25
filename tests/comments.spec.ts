import { test, expect } from "@playwright/test";

test.describe("Comment System", () => {
  test("page loads with heading", async ({ page }) => {
    await page.goto("/");
    await expect(page.locator("h1")).toHaveText("Comments");
  });

  test("submit and display a comment", async ({ page }) => {
    await page.goto("/");

    // Fill in the form
    await page.fill('input[placeholder="Your name"]', "Playwright User");
    await page.fill(
      'textarea[placeholder="Your comment"]',
      "Comment from Playwright!"
    );

    // Submit
    await page.click('button[type="submit"]');

    // Verify the comment appears in the list
    const comment = page.locator(".comment", {
      hasText: "Playwright User",
    });
    await expect(comment).toBeVisible();
    await expect(comment.locator("p")).toHaveText("Comment from Playwright!");
  });

  test("comments persist after reload", async ({ page }) => {
    await page.goto("/");

    // Submit a comment
    await page.fill('input[placeholder="Your name"]', "Reload Tester");
    await page.fill(
      'textarea[placeholder="Your comment"]',
      "Should survive reload"
    );
    await page.click('button[type="submit"]');
    await expect(
      page.locator(".comment", { hasText: "Reload Tester" })
    ).toBeVisible();

    // Reload and verify it's still there
    await page.reload();
    await expect(
      page.locator(".comment", { hasText: "Reload Tester" })
    ).toBeVisible();
  });
});
