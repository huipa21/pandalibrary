import { expect, test } from '@playwright/test';
import { signInRealAdmin } from '../real-auth.js';

// This spec needs the real service worker: the app's offline path is the subject.
test.use({ serviceWorkers: 'allow' });

test.skip(!process.env.PANDA_E2E_BINARY, 'Requires the compiled server and isolated first-run setup');

test('real server renders the fixed overview sections', async ({ page }) => {
	test.setTimeout(90_000);
	await signInRealAdmin(page);
	const sections = page.locator('[data-dashboard-section]');
	await expect(sections).toHaveCount(4);
	await expect.poll(() => sections.evaluateAll((nodes) =>
		nodes.map((node) => node.getAttribute('data-dashboard-section'))
	)).toEqual(['continue_reading', 'recently_added', 'read', 'want_to_read']);
	await expect(page.getByRole('button', { name: 'Configure Dashboard' })).toHaveCount(0);
});
