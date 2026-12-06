import { test, expect, newCaller, newEmail, newRepository, apiKey } from './support';
import type { Page } from '@playwright/test';

// FR-9: the web page in a real browser (docs/spec/web.md). Tagged @browser: make e2e-web runs these, make e2e skips
// them, so CI needs no browser.
test.describe('web page', { tag: '@browser' }, () => {
  test.beforeEach(async ({ page }) => {
    // The stack trusts X-Forwarded-For from localhost: every test gets its own rate limit bucket, as the API tests do.
    await page.setExtraHTTPHeaders({ 'X-Forwarded-For': newCaller() });
  });

  async function saveKey(page: Page, key: string): Promise<void> {
    await page.getByLabel('Ключ', { exact: true }).fill(key);
    await page.getByRole('button', { name: 'Зберегти ключ' }).click();
  }

  test('a person subscribes and sees the subscription in the list', async ({ page }) => {
    const email = newEmail();
    const repository = newRepository();
    await page.goto('/');

    const subscribe = page.getByRole('region', { name: 'Підписка' });
    await expect(subscribe.getByRole('button', { name: 'Підписатися' }), 'no key, no form').toBeDisabled();
    await saveKey(page, apiKey);

    await subscribe.getByLabel('Пошта').fill(email);
    await subscribe.getByLabel(/Репозиторій/).fill(repository);
    await subscribe.getByRole('button', { name: 'Підписатися' }).click();
    await expect(page.locator('#subscribe-status')).toHaveText(
      'Підписку створено. Підтвердіть пошту за посиланням із листа.',
    );

    const list = page.getByRole('region', { name: 'Мої підписки' });
    await list.getByLabel('Пошта').fill(email);
    await list.getByRole('button', { name: 'Показати' }).click();
    const row = list.getByRole('row', { name: new RegExp(repository) });
    await expect(row).toBeVisible();
    await expect(row.getByRole('cell').nth(1)).toHaveText('ні');
    await expect(row.getByRole('cell').nth(2)).toHaveText('v1.0.0');
  });

  test('an unknown repository is reported in words', async ({ page }) => {
    await page.goto('/');
    await saveKey(page, apiKey);

    const subscribe = page.getByRole('region', { name: 'Підписка' });
    await subscribe.getByLabel('Пошта').fill(newEmail());
    await subscribe.getByLabel(/Репозиторій/).fill('e2e/missing');
    await subscribe.getByRole('button', { name: 'Підписатися' }).click();

    await expect(page.locator('#subscribe-status')).toHaveText('Репозиторій не знайдено на GitHub.');
  });

  test('a wrong API key is reported and forgotten', async ({ page }) => {
    await page.goto('/');
    await saveKey(page, 'not-the-key');

    const subscribe = page.getByRole('region', { name: 'Підписка' });
    await subscribe.getByLabel('Пошта').fill(newEmail());
    await subscribe.getByLabel(/Репозиторій/).fill(newRepository());
    await subscribe.getByRole('button', { name: 'Підписатися' }).click();

    await expect(page.locator('#subscribe-status')).toHaveText('Невірний ключ API.');
    await expect(subscribe.getByRole('button', { name: 'Підписатися' }), 'the key is forgotten').toBeDisabled();
    expect(await page.evaluate(() => sessionStorage.length)).toBe(0);
  });

  test('the page loads nothing from another origin and runs no inline code', async ({ page, baseURL }) => {
    const origins = new Set<string>();
    page.on('request', (req) => {
      origins.add(new URL(req.url()).origin);
    });
    const response = await page.goto('/');

    expect(response?.headers()['content-security-policy']).toContain("default-src 'self'");
    await expect(page.getByRole('heading', { name: 'RepoNotifier' })).toBeVisible();
    await expect(page.locator('#key-status')).not.toBeEmpty(); // the script ran under the policy
    expect([...origins]).toEqual([new URL(baseURL ?? '').origin]);
  });
});
