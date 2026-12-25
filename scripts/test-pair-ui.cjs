// Run from the repository root with Playwright and Chrome. Native IPC is simulated.
const assert = require('node:assert/strict');
const { chromium } = require('playwright');
const { pathToFileURL } = require('node:url');

async function check(browser, width, height) {
  const page = await browser.newPage({ viewport: { width, height } });
  const errors = [];
  page.on('pageerror', err => errors.push(err.message));
  await page.addInitScript(() => {
    window.ipc = { postMessage(text) {
      const { cmd, id, payload } = JSON.parse(text);
      let data = { clients: [] };
      if (cmd === 'host_overview') data = { paired: true, config: { server_url: '', name: 'Mac' }, daemon_running: true };
      if (cmd === 'bind_code_create') {
        data = payload.server_url ? { code: '123456' } : { direct: true };
        data.qr_svg = '<svg width="140" height="140"><rect width="140" height="140"/></svg>';
      }
      window.__visorIpcCallback({ id, ok: true, data });
    }};
  });
  await page.goto(pathToFileURL('mac-client/ui/index.html').href);
  const layout = () => page.evaluate(() => [document.documentElement.scrollWidth, document.querySelector('main').offsetWidth]);
  const before = await layout();
  assert.equal(before[0], width);
  await page.click('#btnOpenBind');
  await page.check('#tailDirect');
  assert.deepEqual(await layout(), before);
  await page.click('#btnOpenPair');
  await page.fill('#inServer', 'https://relay.example.com/' + 'a'.repeat(200));
  await page.fill('#inName', '灵镜测试'.repeat(30));
  await page.keyboard.press('Tab');
  assert.deepEqual(await layout(), before);
  await page.click('#btnSubmitPair');
  await page.waitForSelector('#bindModalBg.open');
  assert.equal(await page.textContent('#bindCodeVal'), '123 456');
  await page.keyboard.press('Escape');
  assert.equal(await page.locator('.modal-bg.open').count(), 0);
  assert.deepEqual(await layout(), before);
  assert.deepEqual(errors, []);
  await page.close();
  console.log(width, height, 'passed');
}

(async () => {
  const browser = await chromium.launch({ channel: 'chrome' });
  try {
    await check(browser, 900, 620);
    await check(browser, 1180, 760);
  } finally {
    await browser.close();
  }
})();
