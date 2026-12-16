import { confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import { expect, test, type Page, type Route } from '@playwright/test';

async function authenticate(page: Page, role = 'admin', locale = 'en') {
	await page.route('**/api/v1/sync/pull?*', (route) =>
		route.fulfill({ json: { cursor: 0, user_books: [], reading_progress: [], highlights: [], user_settings: [] } })
	);
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) =>
		route.fulfill({ json: { user: { id: 1, username: 'admin', display_name: 'Admin', role, locale } } })
	);
	await page.route('**/api/v1/admin/users?*', (route) =>
		route.fulfill({
			json: {
				items: [1, 5, 9, 404].map((id) => ({
					id, username: `user${id}`, display_name: '', role: id === 1 ? 'admin' : 'user',
					locale: 'en', disabled: false, created_at: stamp, updated_at: stamp
				})),
				next_cursor: null
			}
		})
	);
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
}

function problem(route: Route, status: number, detail = 'server detail that must not be shown') {
	return route.fulfill({ status, contentType: 'application/problem+json', body: JSON.stringify({ title: 'Problem', status, detail }) });
}

const stamp = '2026-11-03T08:00:00Z';
const library = (id: number, name: string, slug: string) => ({ id, name, slug, created_at: stamp, updated_at: stamp });

test('hides the admin area from readers and blocks direct navigation', async ({ page }) => {
	await authenticate(page, 'user');
	await page.goto('/');
	await expect(page.getByRole('navigation').first()).toBeVisible();
	await expect(page.getByRole('link', { name: 'Admin Panel', exact: true })).toHaveCount(0);
	await page.goto('/admin');
	await expect(page.getByText('Only administrators can open this area.')).toBeVisible();
	await expect(page.getByRole('navigation', { name: 'Administration sections' })).toHaveCount(0);
});

test('Admin Panel opens the admin sidebar and Exit Admin restores the normal menu', async ({ page }) => {
	await authenticate(page);
	await page.goto('/');
	await page.getByRole('button', { name: 'Account Menu', exact: true }).click();
	await expect(page.getByRole('menuitem', { name: 'Admin Panel', exact: true })).toHaveCount(0);
	await page.keyboard.press('Escape');

	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	const adminPanel = sidebar.getByRole('link', { name: 'Admin Panel', exact: true });
	await expect(adminPanel).toHaveAttribute('href', '/admin');
	await adminPanel.click();
	await expect(page).toHaveURL('/admin/users');
	const adminNav = page.getByRole('navigation', { name: 'Administration sections' });
	await expect(adminNav.getByRole('link', { name: 'Users', exact: true })).toHaveAttribute('aria-current', 'page');
	await expect(page.getByRole('navigation', { name: 'Main navigation' })).toHaveCount(0);
	await adminNav.getByRole('link', { name: 'Exit Admin', exact: true }).click();
	await expect(page).toHaveURL('/');
	await expect(page.getByRole('navigation', { name: 'Main navigation' })).toBeVisible();
	await expect(page.getByRole('navigation', { name: 'Administration sections' })).toHaveCount(0);
});

test('administrators reach the admin area in Chinese', async ({ page }) => {
	await authenticate(page, 'admin', 'zh');
	await page.goto('/');
	await page.getByRole('link', { name: '管理面板', exact: true }).click();
	await expect(page).toHaveURL('/admin/users');
	await expect(page.getByRole('heading', { level: 1, name: '用户', exact: true })).toHaveClass('sr-only');
	const adminNav = page.getByRole('navigation', { name: '管理分区' });
	await expect(adminNav.getByRole('link', { name: '用户', exact: true })).toHaveAttribute('aria-current', 'page');
	await expect(adminNav.getByRole('link', { name: '退出管理', exact: true })).toHaveAttribute('href', '/');
	await page.getByRole('button', { name: '用户账号', exact: true }).click();
	await expect(page.getByText('pandalibrary user create --username <name>')).toBeVisible();
});

test('Users searches all pages and exposes selection-aware actions above numbered rows', async ({ page }) => {
	await authenticate(page);
	const accounts = [
		{ id: 20, username: 'alpha', display_name: 'Alpha Person', role: 'user', locale: 'en', disabled: false, created_at: stamp, updated_at: stamp },
		{ id: 42, username: 'beta', display_name: 'Beta Person', role: 'user', locale: 'zh', disabled: true, created_at: stamp, updated_at: stamp }
	];
	const changes: number[] = [];
	const queries: URLSearchParams[] = [];
	await page.route('**/api/v1/admin/users?*', (route) => {
		const params = new URL(route.request().url()).searchParams;
		queries.push(params);
		const items = params.get('q') ? accounts.filter((user) => user.display_name.includes(params.get('q')!))
			: params.has('cursor') ? [accounts[1]] : [accounts[0]];
		return route.fulfill({ json: { items, next_cursor: params.get('q') || params.has('cursor') ? null : 'second' } });
	});
	await page.route('**/api/v1/admin/users/*', (route) => {
		const id = Number(new URL(route.request().url()).pathname.split('/').pop());
		changes.push(id);
		const user = accounts.find((item) => item.id === id)!;
		user.disabled = route.request().postDataJSON().disabled;
		return route.fulfill({ json: { user } });
	});
	await page.goto('/admin');
	await expect(page).toHaveURL('/admin/users');
	const tabs = page.getByRole('navigation', { name: 'Administration sections' });
	await expect(tabs.getByRole('link', { name: 'Overview', exact: true })).toHaveCount(0);
	await expect(tabs.getByRole('link', { name: 'Uploads', exact: true })).toBeVisible();
	await expect(tabs.getByRole('link', { name: 'Backup', exact: true })).toBeVisible();
	await expect(page.getByRole('button', { name: 'Create Account', exact: true })).toBeVisible();
	await expect(page.getByRole('heading', { name: 'User Accounts', exact: true })).toHaveCount(0);
	await expect(page.getByText('pandalibrary user create --username <name>')).toHaveCount(0);
	await page.getByRole('button', { name: 'User Accounts', exact: true }).click();
	await expect(page.getByText('pandalibrary user create --username <name>')).toBeVisible();
	await expect(page.getByRole('toolbar')).toHaveCount(0);
	const alpha = page.getByRole('row').filter({ has: page.getByRole('cell', { name: 'alpha', exact: true }) });
	await expect(alpha.getByRole('cell').first()).toHaveText('1');
	await page.getByRole('button', { name: 'Load more users' }).click();
	const beta = page.getByRole('row').filter({ has: page.getByRole('cell', { name: 'beta', exact: true }) });
	await expect(beta.getByRole('cell').first()).toHaveText('2');
	await page.getByRole('checkbox', { name: 'Select alpha', exact: true }).check();
	const toolbar = page.getByRole('toolbar');
	await expect(toolbar.getByRole('button', { name: 'Edit', exact: true })).toBeEnabled();
	await expect(toolbar.getByRole('button', { name: 'Disable', exact: true })).toBeEnabled();
	await expect(toolbar.getByRole('button', { name: 'Enable', exact: true })).toHaveCount(0);
	await expect(page.getByRole('checkbox', { name: 'Select all loaded users' })).toHaveJSProperty('indeterminate', true);
	await page.getByRole('checkbox', { name: 'Select all loaded users' }).check();
	await expect(toolbar.getByRole('button', { name: 'Edit', exact: true })).toBeDisabled();
	await expect(toolbar.getByRole('button', { name: 'Disable', exact: true })).toBeEnabled();
	await expect(toolbar.getByRole('button', { name: 'Enable', exact: true })).toHaveCount(0);
	await confirmInApp(page, () => toolbar.getByRole('button', { name: 'Disable', exact: true }).click());
	await expect(page.getByText('Completed for 1 account(s).')).toBeVisible();
	expect(changes).toEqual([20]);
	await expect(page.getByRole('toolbar')).toHaveCount(0);
	await page.getByRole('button', { name: 'Load more users' }).click();
	await page.getByRole('checkbox', { name: 'Select beta', exact: true }).check();
	await expect(toolbar.getByRole('button', { name: 'Enable', exact: true })).toBeEnabled();
	await expect(toolbar.getByRole('button', { name: 'Disable', exact: true })).toHaveCount(0);
	await page.getByRole('checkbox', { name: 'Select beta', exact: true }).uncheck();
	await expect(page.getByRole('toolbar')).toHaveCount(0);
	const search = page.getByRole('search', { name: 'Search Accounts' });
	await expect(search.getByLabel('Category')).toHaveCount(0);
	await search.getByRole('searchbox').fill('Beta');
	await search.getByRole('searchbox').press('Enter');
	await expect(alpha).toHaveCount(0);
	await expect(beta.getByRole('cell').first()).toHaveText('1');
	expect(queries.at(-1)?.get('q')).toBe('Beta');
	expect(queries.at(-1)?.has('category')).toBe(false);
	expect(queries.at(-1)?.has('cursor')).toBe(false);
	await page.getByRole('checkbox', { name: 'Select beta', exact: true }).check();
	await search.getByRole('searchbox').fill('Not found');
	await search.getByRole('searchbox').press('Enter');
	await expect(page.getByText('No users found.')).toBeVisible();
	await expect(page.getByRole('toolbar')).toHaveCount(0);
});

test('creates an encrypted server backup and stages a confirmed replacement restore', async ({ page }) => {
	await authenticate(page);
	const passphrase = 'correct horse battery staple';
	const set = '0123456789abcdef0123456789abcdef';
	const backup = {
		name: `full-20261215-055447-${set}.tar.gz.age`, set, size_bytes: 1048576, created_at: stamp, encrypted: true,
		media: { entries: 3, bytes: 2097152, linked: true, parts: 2, part_size: 1073741824 }
	};
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	let phase: 'idle' | 'running' | 'completed' = 'idle';
	let runningSeen = false;
	let pending = false;
	let createBody: unknown;
	let restoreBody: unknown;
	let applyBody: unknown;
	await page.route('**/api/v1/admin/backups', (route) => {
		if (route.request().method() === 'POST') {
			createBody = route.request().postDataJSON();
			phase = 'running';
			runningSeen = false;
			return route.fulfill({ status: 202, json: { status: 'accepted' } });
		}
		const running = phase === 'running';
		const progress = running
			? {
				state: 'running', operation: 'create', phase: 'linking', package: 'media', percent: 42,
				entries_done: 2, entries_total: 5, bytes_done: 1024, bytes_total: 2048,
				current: 'files/ab/example.epub'
			}
			: phase === 'completed'
				? { ...idle, state: 'completed', operation: 'create', percent: 100, backup }
				: idle;
		const backups = phase === 'completed' ? [backup] : [];
		if (running && runningSeen) phase = 'completed';
		if (running) runningSeen = true;
		return route.fulfill({ json: { backups, restore_pending: pending, progress } });
	});
	await page.route('**/api/v1/admin/backups/restore', (route) => {
		restoreBody = route.request().postDataJSON();
		pending = true;
		return route.fulfill({
			status: 202,
			json: { status: 'staged', kind: 'database', missing: 0, total: 3, restore_pending: true, restart_required: true }
		});
	});
	await page.route('**/api/v1/admin/backups/apply', (route) => {
		applyBody = route.request().postDataJSON();
		return route.fulfill({
			status: 202,
			json: { status: 'restarting', restart_in_seconds: 30, restart_at: '2026-12-15T06:00:30Z' }
		});
	});
	await page.goto('/admin/backup');
	await expect(page.getByText('No backups saved on this server.')).toBeVisible();
	await page.getByRole('button', { name: 'Create Backup', exact: true }).click();
	const createDialog = page.getByRole('dialog', { name: 'Create Encrypted Backup' });
	await createDialog.getByLabel('Backup Passphrase').fill(passphrase);
	await createDialog.getByLabel('Confirm passphrase').fill(passphrase);
	await createDialog.getByRole('button', { name: 'Create Encrypted Backup' }).click();
	await expect(page.getByRole('status').filter({ hasText: 'Snapshotting media' })).toBeVisible();
	await expect(page.getByText(`Encrypted backup saved on the server: ${backup.name}`)).toBeVisible();
	expect(createBody).toEqual({ passphrase });
	const item = page.getByRole('row').filter({ hasText: 'full-20261215-055447' });
	await expect(item).toContainText('1 MB');
	await expect(item).toContainText('2 MB');
	await expect(item).toContainText('Encrypted');
	await expect(item).toContainText('Media');
	await expect(item.getByRole('link', { name: `Download ${backup.name}` })).toHaveAttribute('href', `/api/v1/admin/backups/${backup.name}`);
	const mediaButton = item.getByRole('button', { name: `Media ${backup.name}` });
	await expect(mediaButton).toBeEnabled();
	await mediaButton.click();
	const mediaDialog = page.getByRole('dialog', { name: 'Media Volumes' });
	await expect(mediaDialog.getByText('Part 1 of 2')).toBeVisible();
	await expect(mediaDialog.getByRole('link', { name: /Part 1 of 2/ })).toHaveAttribute(
		'href', `/api/v1/admin/backups/media/${set}?part=1`
	);
	await mediaDialog.getByTestId('dialog-close').click();
	await expect(mediaDialog).toHaveCount(0);
	const restoreButton = item.getByRole('button', { name: `Restore ${backup.name}` });
	await confirmInApp(page, () => restoreButton.click(), false);
	await expect(page.getByRole('dialog', { name: 'Restore Backup' })).toHaveCount(0);
	expect(restoreBody).toBeUndefined();
	await confirmInApp(page, () => restoreButton.click());
	const restoreDialog = page.getByRole('dialog', { name: 'Restore Backup' });
	await expect(restoreDialog.getByText(`Backup: ${backup.name}`)).toBeVisible();
	await restoreDialog.getByLabel('Backup Passphrase').fill(passphrase);
	await restoreDialog.getByRole('button', { name: 'Restore Backup' }).click();
	await expect(page.getByText('Restore is staged. The site is in maintenance mode and restarts automatically in about 30 seconds to apply it; writes made in that window are discarded.')).toBeVisible();
	expect(restoreBody).toEqual({ name: backup.name, confirm: true, passphrase });
	expect(applyBody).toEqual({});
	await expect(page.getByText(/Restarting in \d+s/)).toBeVisible();
	await expect(page.getByRole('button', { name: 'Cancel Staged Restore' })).toBeEnabled();
	await expect(page.getByRole('button', { name: 'Turn On Maintenance Mode' })).toHaveAttribute('aria-pressed', 'false');
	await expect(page.getByRole('button', { name: 'Create Backup', exact: true })).toBeDisabled();
	await page.reload();
	await expect(page.getByText('Restore is staged. The site is in maintenance mode and restarts automatically in about 30 seconds to apply it; writes made in that window are discarded.')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Upload Backup', exact: true })).toBeDisabled();
});

test('reports the finished restore without a manual refresh', async ({ page }) => {
	await authenticate(page);
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	const backup = {
		name: 'full-20261216-124534-0123456789abcdef0123456789abcdef.tar.gz.age',
		size_bytes: 53760, created_at: stamp, encrypted: true
	};
	const passphrase = 'correct horse battery staple';
	let pending = false;
	let maintenance = false;
	await page.route('**/api/v1/site', (route) =>
		route.fulfill({ json: { maintenance: maintenance ? { enabled: true, reason: 'restore' } : { enabled: false } } }));
	await page.route('**/api/v1/admin/backups', (route) =>
		route.fulfill({ json: { backups: [backup], restore_pending: pending, progress: idle } }));
	await page.route('**/api/v1/admin/backups/restore', (route) => {
		pending = true;
		return route.fulfill({
			status: 202,
			json: { status: 'staged', kind: 'database', missing: 0, total: 3, restore_pending: true, restart_required: true }
		});
	});
	await page.route('**/api/v1/admin/backups/apply', (route) => {
		pending = false;
		maintenance = true;
		return route.fulfill({
			status: 202,
			json: { status: 'restarting', restart_in_seconds: 5, restart_at: stamp }
		});
	});
	await page.goto('/admin/backup');
	const item = page.getByRole('row').filter({ hasText: 'full-20261216-124534' });
	await confirmInApp(page, () => item.getByRole('button', { name: `Restore ${backup.name}` }).click());
	const dialog = page.getByRole('dialog', { name: 'Restore Backup' });
	await dialog.getByLabel('Backup Passphrase').fill(passphrase);
	await dialog.getByRole('button', { name: 'Restore Backup' }).click();
	// The banner must appear right away instead of waiting for the ten-second site poll.
	await expect(page.getByText('Maintenance Mode', { exact: true })).toBeVisible({ timeout: 3_000 });
	await expect(page.getByRole('progressbar')).toBeVisible();
	await expect(page.getByTestId('toast').filter({
		hasText: 'Backup restored. Turn off maintenance mode when you have verified the data.'
	})).toBeVisible({ timeout: 15_000 });
	await expect(page.getByText(/^Restore is staged/)).toHaveCount(0);
});

test('counts the maintenance restart down every second', async ({ page }) => {
	await authenticate(page);
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	await page.route('**/api/v1/site', (route) =>
		route.fulfill({ json: { maintenance: { enabled: true, reason: 'restore', restarts_in_seconds: 30 } } }));
	await page.route('**/api/v1/admin/backups', (route) =>
		route.fulfill({ json: { backups: [], restore_pending: true, progress: idle } }));
	await page.goto('/admin/backup');
	const countdown = page.getByText(/Restarting in \d+s/).first();
	await expect(countdown).toBeVisible();
	const before = Number(/Restarting in (\d+)/.exec((await countdown.textContent()) ?? '')?.[1]);
	await page.waitForTimeout(1500);
	const after = Number(/Restarting in (\d+)/.exec((await countdown.textContent()) ?? '')?.[1]);
	expect(before).toBeGreaterThan(0);
	expect(after).toBeLessThanOrEqual(before - 1);
});

test('deletes a server backup after confirmation', async ({ page }) => {
	await authenticate(page);
	const backup = { name: 'pandalibrary-test.tar.gz.age', size_bytes: 1048576, created_at: stamp, encrypted: true };
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	let deleted = '';
	await page.route('**/api/v1/admin/backups', (route) =>
		route.fulfill({ json: { backups: [backup], restore_pending: false, progress: idle } }));
	await page.route(`**/api/v1/admin/backups/${backup.name}`, (route) => {
		if (route.request().method() === 'DELETE') {
			deleted = backup.name;
			return route.fulfill({ status: 204 });
		}
		return problem(route, 404);
	});
	await page.goto('/admin/backup');
	const item = page.getByRole('row').filter({ hasText: backup.name });
	await confirmInApp(page, () => item.getByRole('button', { name: `Delete ${backup.name}` }).click(), true, (message) =>
		expect(message).toContain(backup.name));
	await expect(page.getByTestId('toast').filter({ hasText: `Backup deleted: ${backup.name}` })).toBeVisible();
	await expect(item).toHaveCount(0);
	expect(deleted).toBe(backup.name);
});

test('shows why a staged restore was rejected at startup', async ({ page }) => {
	await authenticate(page);
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	const reason = 'staged restore rejected; live data unchanged: staged database is corrupt';
	await page.route('**/api/v1/admin/backups', (route) =>
		route.fulfill({
			json: {
				backups: [], restore_pending: false, progress: idle,
				restore_error: reason, restore_failed_at: stamp
			}
		}));
	await page.goto('/admin/backup');
	const alert = page.getByRole('main').getByRole('alert');
	await expect(alert).toContainText('The last staged restore was rejected at startup. The server is running on the current data.');
	await expect(alert.getByRole('button', { name: 'Try again', exact: true })).toBeVisible();
	const detail = page.locator('main p').filter({ hasText: reason });
	await expect(detail).toBeVisible();
	await expect(detail).toContainText(/Nov \d{1,2}, 2026/);
	await expect(detail).toContainText(/\d{1,2}:\d{2}/);
});

test('uploads an encrypted backup for restore and reports invalid archives without staging', async ({ page }) => {
	await authenticate(page);
	const idle = { state: 'idle', percent: 0, entries_done: 0, entries_total: 0, bytes_done: 0, bytes_total: 0 };
	await page.route('**/api/v1/admin/backups', (route) =>
		route.fulfill({ json: { backups: [], restore_pending: false, progress: idle } }));
	const passphrase = 'correct horse battery staple';
	let multipart = '';
	await page.route('**/api/v1/admin/backups/restore', (route) => {
		multipart = route.request().postData() ?? '';
		return problem(route, 400);
	});
	await page.goto('/admin/backup');
	await confirmInApp(page, () => page.locator('input[type="file"]').setInputFiles({
		name: 'saved.tar.gz.age', mimeType: 'application/octet-stream', buffer: Buffer.from('not a real archive')
	}));
	const dialog = page.getByRole('dialog', { name: 'Restore Backup' });
	await expect(dialog.getByText('Backup: saved.tar.gz.age')).toBeVisible();
	await dialog.getByLabel('Backup Passphrase').fill(passphrase);
	await dialog.getByRole('button', { name: 'Restore Backup' }).click();
	await expect(page.getByRole('alert')).toContainText('This backup is invalid, damaged, incompatible, or cannot be restored safely.');
	expect(multipart).toContain('name="file"; filename="saved.tar.gz.age"');
	expect(multipart).toContain('name="confirm"\r\n\r\ntrue');
	expect(multipart).toContain('name="kind"\r\n\r\ndatabase');
	expect(multipart).toContain('name="passphrase"\r\n\r\n' + passphrase);
	await expect(page.getByRole('button', { name: 'Create Backup', exact: true })).toBeEnabled();
	await expect(page.getByText('Restore is staged.', { exact: false })).toHaveCount(0);
});

test('manages libraries and access grants with conflicts', async ({ page }) => {
	await authenticate(page);
	let libraries = [library(1, 'Main', 'main'), library(2, 'Comics', 'comics')];
	let grants = [{ user_id: 7, granted_at: stamp }];
	const requests: string[] = [];
	await page.route('**/api/v1/admin/libraries**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		requests.push(`${request.method()} ${url.pathname}`);
		if (url.pathname === '/api/v1/admin/libraries') {
			if (request.method() === 'POST') {
				const body = request.postDataJSON() as { name: string; slug: string };
				if (body.slug === 'main') return problem(route, 409);
				const created = library(3, body.name, body.slug);
				libraries = [...libraries, created];
				return route.fulfill({ status: 201, json: { library: created } });
			}
			return route.fulfill({ json: { items: libraries, next_cursor: null } });
		}
		if (url.pathname === '/api/v1/admin/libraries/1' && request.method() === 'DELETE') return problem(route, 409);
		if (url.pathname === '/api/v1/admin/libraries/2' && request.method() === 'DELETE') {
			libraries = libraries.filter((item) => item.id !== 2);
			return route.fulfill({ json: { deleted: true } });
		}
		if (url.pathname === '/api/v1/admin/libraries/1/access') return route.fulfill({ json: { items: grants, next_cursor: null } });
		if (url.pathname === '/api/v1/admin/libraries/1/access/9' && request.method() === 'PUT') {
			grants = [...grants, { user_id: 9, granted_at: stamp }];
			return route.fulfill({ json: { granted: true } });
		}
		if (url.pathname === '/api/v1/admin/libraries/1/access/1' && request.method() === 'PUT') return problem(route, 400);
		if (url.pathname === '/api/v1/admin/libraries/1/access/7' && request.method() === 'DELETE') {
			grants = grants.filter((item) => item.user_id !== 7);
			return route.fulfill({ json: { revoked: true } });
		}
		return problem(route, 404);
	});

	await page.goto('/admin/libraries');
	const createForm = page.getByRole('region', { name: 'New Library' });
	await createForm.getByLabel('Name').fill('Main Copy');
	await createForm.getByLabel('Slug').fill('main');
	await createForm.getByRole('button', { name: 'Create library' }).click();
	await expect(page.getByText('Another library already uses this name or slug.')).toBeVisible();
	await expect(createForm.getByLabel('Name')).toHaveValue('Main Copy');
	await expect(page.getByText('server detail that must not be shown')).toHaveCount(0);

	await createForm.getByLabel('Slug').fill('main-copy');
	await createForm.getByRole('button', { name: 'Create library' }).click();
	await expect(page.getByText('Created “Main Copy”.')).toBeVisible();
	await expect(page.getByRole('listitem', { name: 'Main Copy' })).toBeVisible();

	await page.getByRole('button', { name: 'Delete Main', exact: true }).click();
	let deleteDialog = page.getByRole('dialog', { name: 'Delete', exact: true });
	await deleteDialog.getByLabel('Move All Books To').selectOption({ label: 'Comics' });
	await deleteDialog.getByRole('button', { name: 'Delete', exact: true }).click();
	await expect(deleteDialog.getByRole('alert')).toContainText('The library could not be deleted');
	await deleteDialog.getByRole('button', { name: 'Cancel', exact: true }).click();

	await page.getByRole('button', { name: 'Delete Comics', exact: true }).click();
	deleteDialog = page.getByRole('dialog', { name: 'Delete', exact: true });
	await deleteDialog.getByLabel('Move All Books To').selectOption({ label: 'Main' });
	await deleteDialog.getByRole('button', { name: 'Delete', exact: true }).click();
	await expect(page.getByText('Deleted “Comics”.')).toBeVisible();
	await expect(page.getByRole('listitem', { name: 'Comics' })).toHaveCount(0);

	await page.getByRole('button', { name: 'Manage Access Main', exact: true }).click();
	const accessPanel = page.getByRole('region', { name: 'Access to “Main”' });
	await expect(accessPanel.getByRole('cell', { name: '7', exact: true })).toBeVisible();
	await accessPanel.getByLabel('User ID').selectOption('1');
	await accessPanel.getByRole('button', { name: 'Grant access' }).click();
	await expect(accessPanel.getByText('Access could not be granted. Administrators already see every library.')).toBeVisible();
	await accessPanel.getByLabel('User ID').selectOption('9');
	await accessPanel.getByRole('button', { name: 'Grant access' }).click();
	await expect(page.getByTestId('toast').getByText('User #9 can now see “Main”.')).toBeVisible();
	await expect(accessPanel.getByRole('cell', { name: '9', exact: true })).toBeVisible();

	await confirmInApp(page, () => accessPanel.getByRole('button', { name: 'Remove for user #7' }).click());
	await expect(page.getByTestId('toast').getByText('User #7 can no longer see “Main”.')).toBeVisible();
	await expect(accessPanel.getByRole('cell', { name: '7', exact: true })).toHaveCount(0);
	expect(requests).toContain('PUT /api/v1/admin/libraries/1/access/9');
});

test('shows compact import history, search, deleted titles, and live status updates', async ({ page }) => {
	await authenticate(page);
	await page.clock.install();
	const older = {
		id: 4, source: 'drop_folder', library_id: 2, user_id: null, uploaded_by: null, original_name: 'old.cbz', sha256: 'x',
		status: 'failed', error: 'could not read [drop]/old.cbz', book_id: null, book_title: null, book_deleted: false,
		duplicate_of_book_id: null, created_at: stamp, finished_at: stamp
	};
	const removed = {
		id: 3, source: 'upload', library_id: 1, user_id: 1, uploaded_by: 'admin', original_name: 'removed.epub', sha256: null,
		status: 'imported', error: null, book_id: null, book_title: 'Removed Book', book_deleted: true,
		duplicate_of_book_id: null, created_at: stamp, finished_at: stamp
	};
	const pending = {
		id: 5, source: 'upload', library_id: 1, user_id: 1, uploaded_by: 'admin', original_name: 'Dune.epub', sha256: null,
		status: 'pending', error: null, book_id: null, book_title: null, book_deleted: false,
		duplicate_of_book_id: null, created_at: stamp, finished_at: null
	};
	let calls = 0;
	let lastSearch = '';
	await page.route('**/api/v1/imports?*', (route) => {
		const search = new URL(route.request().url()).searchParams.get('q') ?? '';
		lastSearch = search;
		if (search === 'Removed') return route.fulfill({ json: { items: [removed], next_cursor: null } });
		if (search === 'nothing') return route.fulfill({ json: { items: [], next_cursor: null } });
		calls += 1;
		const current = calls >= 2
			? { ...pending, status: 'imported', book_id: 77, book_title: 'Dune', finished_at: stamp }
			: pending;
		return route.fulfill({ json: { items: [removed, current, older], next_cursor: null } });
	});

	await page.goto('/admin/imports');
	await expect(page.getByLabel('Book file')).toHaveCount(0);
	await expect(page.getByLabel('Library', { exact: true })).toHaveCount(0);
	await expect(page.getByRole('searchbox', { name: 'Search Uploads' })).toBeVisible();
	for (const name of ['Name', 'Job', 'By', 'Status', 'Uploaded']) {
		await expect(page.getByRole('columnheader', { name, exact: true })).toBeVisible();
	}
	await expect(page.getByText('Drop folder')).toHaveCount(0);
	await expect(page.getByText('could not read [drop]/old.cbz')).toHaveCount(0);

	const jobRow = page.getByRole('row').filter({ hasText: '#5' });
	await expect(jobRow).toContainText('Dune.epub');
	await expect(jobRow).toContainText('admin');
	await expect(jobRow.getByText('Waiting')).toBeVisible();

	const removedRow = page.getByRole('row').filter({ hasText: 'Removed Book' });
	await expect(removedRow.locator('span.line-through')).toHaveClass(/text-red-700/);
	await expect(removedRow.getByRole('link')).toHaveCount(0);

	await page.clock.runFor(3100);
	await expect(jobRow.getByText('Uploaded')).toBeVisible();
	await expect(jobRow.getByRole('link', { name: 'Dune', exact: true })).toHaveAttribute('href', '/books/77');
	await page.clock.runFor(30_000);
	expect(calls).toBe(2);

	const main = page.getByRole('main');
	const search = main.getByRole('search');
	const uploadsBox = search.getByRole('searchbox', { name: 'Search Uploads' });
	await uploadsBox.fill('Removed');
	await uploadsBox.press('Enter');
	await expect.poll(() => lastSearch).toBe('Removed');
	await expect(page.getByRole('row')).toHaveCount(2);
	await expect(page.getByText('Removed Book')).toBeVisible();
	await expect(page.getByText('Dune')).toHaveCount(0);

	await uploadsBox.fill('nothing');
	await uploadsBox.press('Enter');
	await expect(page.getByText('No uploads match your search.')).toBeVisible();
});

test('edits metadata providers, orders enabled first and masks stored API keys', async ({ page }) => {
	await authenticate(page);
	let providers = [
		{ provider: 'neodb', enabled: true, priority: 20, base_url: null as string | null, has_token: true, updated_at: stamp },
		{ provider: 'openlibrary', enabled: true, priority: 10, base_url: null as string | null, has_token: false, updated_at: stamp },
		{ provider: 'douban', enabled: false, priority: 1, base_url: null as string | null, has_token: false, updated_at: stamp }
	];
	const patches: unknown[] = [];
	await page.route('**/api/v1/admin/metadata/providers**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (request.method() === 'GET') return route.fulfill({ json: { providers, catalog: [] } });

		const name = decodeURIComponent(url.pathname.split('/').pop() as string);
		const body = request.postDataJSON() as Record<string, unknown>;
		patches.push(body);
		if (body.base_url === 'https://bad.example') return problem(route, 400);
		providers = providers.map((item) => item.provider === name
			? {
				...item,
				...(body.enabled !== undefined ? { enabled: body.enabled as boolean } : {}),
				...(body.priority !== undefined ? { priority: body.priority as number } : {}),
				...(body.base_url !== undefined ? { base_url: body.base_url as string | null } : {}),
				...(body.api_token !== undefined ? { has_token: body.api_token !== null } : {})
			}
			: item);
		return route.fulfill({ json: { provider: providers.find((item) => item.provider === name) } });
	});

	await page.goto('/admin/providers');
	const rowNames = () => page.locator('tbody tr').evaluateAll((rows) =>
		rows.map((row) => row.querySelector('button')?.textContent?.trim() ?? '')
	);
	await expect.poll(rowNames).toEqual(['Open Library', 'NeoDB', 'Douban']);
	await expect(page.getByRole('button', { name: 'Add provider' })).toHaveCount(0);

	const openlibraryRow = page.getByRole('button', { name: 'Open Library' });
	await openlibraryRow.click();
	const dialog = page.getByRole('dialog');
	await expect(dialog.getByRole('heading', { name: 'Open Library' })).toBeVisible();
	await expect(dialog.getByRole('textbox', { name: 'API Key' })).toBeDisabled();
	await expect(dialog.getByRole('textbox', { name: 'API Key' })).toHaveAttribute('placeholder', 'No API key required');
	await dialog.getByRole('button', { name: 'Cancel' }).click();

	const neodbRow = page.getByRole('button', { name: 'NeoDB' });
	await neodbRow.click();
	await expect(dialog.getByRole('heading', { name: 'NeoDB' })).toBeVisible();
	await expect(dialog.getByRole('switch', { name: 'Disable NeoDB' })).toHaveAttribute('aria-checked', 'true');
	await expect(dialog.getByRole('textbox', { name: 'API Key' })).toHaveValue('************');
	await expect(dialog.getByRole('button', { name: 'Clear API Key' })).toBeVisible();
	await expect(dialog.getByRole('button', { name: 'Remove provider' })).toHaveCount(0);

	await dialog.getByLabel('Priority').fill('0');
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog.getByText('Enter a positive whole number from 1 to 10000.')).toBeVisible();
	await dialog.getByLabel('Priority').fill('5');
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Saved NeoDB.')).toBeVisible();
	expect(patches.at(-1)).toEqual({ priority: 5 });
	await expect.poll(rowNames).toEqual(['NeoDB', 'Open Library', 'Douban']);

	await neodbRow.click();
	await dialog.getByRole('button', { name: 'Clear API Key' }).click();
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog.getByText('Set an API key before enabling this provider.')).toBeVisible();
	await dialog.getByRole('switch', { name: 'Disable NeoDB' }).click();
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(page.getByText('Saved NeoDB.')).toBeVisible();
	expect(patches.at(-1)).toEqual({ api_token: null, enabled: false });
	await expect.poll(rowNames).toEqual(['Open Library', 'Douban', 'NeoDB']);

	await neodbRow.click();
	await expect(dialog.getByRole('textbox', { name: 'API Key' })).toHaveValue('');
	await expect(dialog.getByRole('textbox', { name: 'API Key' })).toHaveAttribute('placeholder', 'API key required to enable this provider');
	await expect(dialog.getByRole('button', { name: 'Clear API Key' })).toHaveCount(0);
	await dialog.getByRole('switch', { name: 'Enable NeoDB' }).click();
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog.getByText('Set an API key before enabling this provider.')).toBeVisible();
	await dialog.getByRole('textbox', { name: 'API Key' }).fill('secret');
	await dialog.getByLabel('Server address').fill('https://bad.example');
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog.getByText('The server rejected these provider settings.')).toBeVisible();
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await expect(dialog).toHaveCount(0);
});

test('runs maintenance jobs and handles a job that is already running', async ({ page }) => {
	await authenticate(page);
	await page.clock.install();
	let backup = { name: 'backup', schedule: '24h0m0s', status: 'idle', last_run: null as unknown };
	let polls = 0;
	await page.route('**/api/v1/admin/maintenance**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		if (request.method() === 'POST') {
			if (url.pathname.endsWith('/wal-checkpoint')) return problem(route, 409);
			backup = { ...backup, status: 'accepted', last_run: { id: 'r1', status: 'accepted', accepted_at: stamp } };
			return route.fulfill({ status: 202, json: { run: backup.last_run } });
		}
		if (backup.status !== 'idle') {
			polls += 1;
			if (polls >= 2) backup = { ...backup, status: 'completed', last_run: { id: 'r1', status: 'completed', accepted_at: stamp, completed_at: stamp } };
		}
		return route.fulfill({
			json: { jobs: [backup, { name: 'wal-checkpoint', schedule: '5m0s', status: 'idle', last_run: null }] }
		});
	});
	await page.goto('/admin/maintenance');
	const backupCard = page.getByRole('listitem').filter({ hasText: 'Database backup' });
	await expect(backupCard.getByText('Every 24 h')).toBeVisible();
	await expect(backupCard.getByText('Not since the server started')).toBeVisible();
	await page.getByRole('button', { name: 'Maintenance' }).click();
	await expect(page.getByText('Scheduled jobs keep the database and storage healthy. You can also run one now.')).toBeVisible();
	await expect(page.getByText('resets when the server restarts')).toBeVisible();
	await page.keyboard.press('Escape');

	await confirmInApp(page, () => page.getByRole('button', { name: 'Run Database backup now' }).click());
	await expect(backupCard.getByText('“Database backup” was started.')).toBeVisible();
	await expect(backupCard.getByRole('button', { name: 'Run Database backup now' })).toBeDisabled();
	await page.clock.runFor(2100);
	await page.clock.runFor(2100);
	await expect(backupCard.getByText('Completed').first()).toBeVisible();
	await expect(backupCard.getByRole('button', { name: 'Run Database backup now' })).toBeEnabled();

	const walCard = page.getByRole('listitem').filter({ hasText: 'Database checkpoint' });
	await expect(walCard.getByText('Every 5 min')).toBeVisible();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Run Database checkpoint now' }).click());
	await expect(walCard.getByText('This job is already running. Its status will refresh automatically.')).toBeVisible();
	await expect(page.getByText('server detail that must not be shown')).toHaveCount(0);
});

test.describe('dictionary provider settings detail', () => {
	const provider = () => ({
		id: 1,
		kind: 'mw-collegiate',
		name: 'Merriam-Webster',
		preset: true,
		signup_url: 'https://dictionaryapi.com/register/index',
		base_url: null as string | null,
		has_api_key: true,
		enabled: true,
		verified: true,
		priority: 10,
		directions: [{ from: 'en', to: 'en', sources: ['mw-collegiate'] }],
		cached_words: 4,
		updated_at: stamp
	});

	async function stubList(page: Page, providers: ReturnType<typeof provider>[] = [provider()]) {
		await page.route('**/api/v1/admin/dictionary/providers', (route) =>
			route.fulfill({ json: { providers, catalog: [], cache_entries: 0 } })
		);
	}

	test('opens dictionary settings from the provider list with the expected structure', async ({ page }) => {
		await authenticate(page);
		await stubList(page);
		await page.goto('/admin/dictionaries');
		await page.getByRole('button', { name: 'Merriam-Webster', exact: true }).click();

		await expect(page).toHaveURL('/admin/dictionaries/1');
		await expect(page.getByRole('heading', { level: 1, name: 'Dictionary Settings' })).toHaveClass('sr-only');
		await expect(page.getByRole('heading', { level: 2, name: 'Merriam-Webster', exact: true })).toBeVisible();
		for (const title of ['Overview', 'Connection', 'Behavior', 'Danger Zone']) {
			await expect(page.getByRole('heading', { level: 3, name: title, exact: true })).toBeVisible();
		}
		await expect(page.getByRole('link', { name: 'Online Dictionaries', exact: true })).toHaveAttribute('href', '/admin/dictionaries');
	});

	test('toggles API key masking on the dictionary settings page', async ({ page }) => {
		await authenticate(page);
		await stubList(page);
		await page.goto('/admin/dictionaries/1');

		const key = page.getByLabel('API Key');
		await expect(key).toHaveAttribute('type', 'password');
		await page.getByRole('button', { name: 'Show', exact: true }).click();
		await expect(key).toHaveAttribute('type', 'text');
		await page.getByRole('button', { name: 'Hide', exact: true }).click();
		await expect(key).toHaveAttribute('type', 'password');
	});

	test('enables Save only after a priority change and persists the patch', async ({ page }) => {
		await authenticate(page);
		await stubList(page);
		let patchBody: unknown;
		await page.route('**/api/v1/admin/dictionary/providers/1', (route) => {
			if (route.request().method() !== 'PATCH') return problem(route, 405);
			patchBody = route.request().postDataJSON();
			return route.fulfill({ json: { provider: { ...provider(), priority: 5 } } });
		});
		await page.goto('/admin/dictionaries/1');

		const save = page.getByRole('button', { name: 'Save', exact: true });
		await expect(save).toBeDisabled();
		await page.getByLabel('Priority').fill('5');
		await expect(save).toBeEnabled();
		await save.click();
		await expect(page.getByTestId('toast').filter({ hasText: 'Saved.' })).toBeVisible();
		expect(patchBody).toEqual({ priority: 5 });
	});

	test('shows a successful connection test inline in the Connection section', async ({ page }) => {
		await authenticate(page);
		await stubList(page);
		await page.route('**/api/v1/admin/dictionary/providers/1/test', (route) => {
			if (route.request().method() !== 'POST') return problem(route, 405);
			return route.fulfill({
				json: {
					status: {
						directions: [{ from: 'en', to: 'ja', sources: ['mw-collegiate'] }],
						sources: [
							{ id: 'mw-collegiate', name: 'Merriam-Webster', license: 'Proprietary', url: 'https://dictionaryapi.com', entries: 100, importedAt: null },
							{ id: 'mw-thesaurus', name: 'Merriam-Webster Thesaurus', license: 'Proprietary', url: 'https://dictionaryapi.com', entries: 80, importedAt: null }
						]
					}
				}
			});
		});
		await page.goto('/admin/dictionaries/1');

		await page.getByRole('button', { name: 'Test Connection', exact: true }).click();
		const connection = page.getByRole('heading', { level: 3, name: 'Connection', exact: true }).locator('..');
		await expect(connection.getByText('Connected and lookup succeeded. Sources available: 2.', { exact: false })).toBeVisible();
	});

	test('deletes a provider after confirmation and returns to the provider list', async ({ page }) => {
		await authenticate(page);
		await stubList(page);
		let deleted = false;
		await page.route('**/api/v1/admin/dictionary/providers/1', (route) => {
			if (route.request().method() !== 'DELETE') return problem(route, 405);
			deleted = true;
			return route.fulfill({ status: 204 });
		});
		await page.goto('/admin/dictionaries/1');

		await confirmInApp(page, () => page.getByRole('button', { name: 'Delete Provider', exact: true }).click());
		await expect(page).toHaveURL('/admin/dictionaries');
		expect(deleted).toBe(true);
		await expect(page.getByTestId('toast').filter({ hasText: 'Provider deleted.' })).toBeVisible();
	});
});
