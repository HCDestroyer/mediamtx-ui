// Helpers shared by the e2e tests.

// section opens a part of a page the way the panel shows it at the current width: a tab above the page on phones and
// tablets, a link in the sidebar's submenu on a desktop (from lg up the page's own tabs are hidden). The submenu is
// published after the page draws, so it waits up to 10 s for either. On a desktop the page then titles the section
// with an h2 of the same name: waiting for it means the section's content is on screen before the test reads it.
exports.section = async (page, name) => {
  const tab = page.getByRole('tab', { name }).first();
  const link = page.getByRole('group').getByRole('link', { name }).first();
  for (let t = 0; t < 100; t++) {
    if (await tab.isVisible().catch(() => false)) {
      await tab.click();
      await page.waitForTimeout(150);
      return;
    }
    if (await link.isVisible().catch(() => false)) {
      await link.click();
      await page.locator('main h2', { hasText: name }).first().waitFor({ timeout: 5000 }).catch(() => {});
      await page.waitForTimeout(150);
      return;
    }
    await page.waitForTimeout(100);
  }
  throw new Error(`section "${name}": no tab or sidebar link with that name`);
};

// reachable waits until a listener the panel just started answers (up to 10 s). A port forwarded into a VM or WSL
// shows up a moment after the agent opens it.
exports.reachable = async (url) => {
  for (let t = 0; t < 50; t++) {
    try { await fetch(url); return; } catch { await new Promise((r) => setTimeout(r, 200)); }
  }
  throw new Error(`${url} does not answer`);
};
