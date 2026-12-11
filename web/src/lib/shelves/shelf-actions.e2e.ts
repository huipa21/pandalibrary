import { expect, test, type Page, type Route } from '@playwright/test';
import type { Shelf, ShelfInput } from './types.js';

test.use({ serviceWorkers: 'block' });

const timestamp = '2026-11-04T00:00:00Z';

type ShelfDraft = ShelfInput;

const shelf = (id: number, name: string, systemKey: string | null = null): Shelf => ({
	id, kind: 'private', owner_id: 1, name, description: null, created_by: 1, visible_book_count: 0,
	created_at: timestamp, updated_at: timestamp, system_key: systemKey
});

function problem(route: Route, status: number) {
	return route.fulfill({
		status, contentType: 'application/problem+json',
		body: JSON.stringify({ status, title: 'Request failed' })
	});
}

async function mockApi(page: Page, options: {
	role?: string;
	locale?: string;
	failSystem?: boolean;
	beforeCreate?: () => Promise<void>;
} = {}) {
	const shelves: Shelf[] = [shelf(7, 'Weekend reads')];
	const requests: ShelfDraft[] = [];

	await page.route((url) => url.pathname.startsWith('/api/v1/'), async (route) => {
		const request = route.request();
		const path = new URL(request.url()).pathname.slice('/api/v1'.length);

		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: { user: {
			id: 1, username: 'reader', display_name: 'Reader',
			role: options.role ?? 'user', locale: options.locale ?? 'en'
		} } });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/me/book-states') return route.fulfill({ json: { items: [] } });
		if (path === '/version') return route.fulfill({ json: {
			version: 'test', commit: 'test', commit_date: timestamp, dirty: false, release: null
		} });
		if (path === '/shelves' && request.method() === 'GET') {
			if (options.failSystem) return problem(route, 503);
			return route.fulfill({ json: { items: shelves, next_cursor: null } });
		}
		if (path === '/shelves' && request.method() === 'POST') {
			const body = request.postDataJSON() as ShelfDraft;
			requests.push(body);
			await options.beforeCreate?.();
			if (body.name === 'Duplicate') return problem(route, 409);
			const created = { ...shelf(20 + shelves.length, body.name), ...body, owner_id: 1 };
			shelves.push(created);
			return route.fulfill({ status: 201, json: { shelf: created } });
		}
		if (path.startsWith('/shelves/system/')) {
			if (options.failSystem) return problem(route, 503);
			const key = path.endsWith('favorites') ? 'favorites' : 'unshelved';
			return route.fulfill({ json: { shelf: shelf(key === 'favorites' ? 8 : 9, key, key) } });
		}
		if (['/books', '/libraries', '/authors', '/series', '/tags'].includes(path) ||
			path.startsWith('/dashboard/sections/')) {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		return problem(route, 404);
	});

	return { requests, shelves };
}

test('the collections toolbar owns creation and the sidebar mounts no actions menu', async ({ page }) => {
	await mockApi(page);
	await page.emulateMedia({ colorScheme: 'light' });
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/shelves');

	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	const section = sidebar.locator('[data-slot="sidebar-collections"]');
	await expect(section.getByRole('button')).toHaveCount(0);
	await expect(section.getByRole('menu')).toHaveCount(0);
	const manage = section.getByRole('link', { name: 'Collections', exact: true });
	await expect(manage).toHaveAttribute('href', '/shelves');
	await expect(manage).toHaveAttribute('aria-current', 'page');

	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { name: 'All Collections', level: 1, exact: true })).toHaveClass('sr-only');
	await expect(main.getByRole('button', { name: 'Create Collection', exact: true })).toHaveCount(0);
	const create = main.getByRole('button', { name: 'New Collection', exact: true });
	await expect(create).toBeVisible();

	await create.click();
	const creator = page.getByRole('dialog', { name: 'Create Collection' });
	await expect(creator).toBeVisible();
	await expect(creator.getByLabel('Collection Name')).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(creator).toHaveCount(0);
	await expect(create).toBeFocused();
});

test('one creation dialog refreshes the collections page', async ({ page }) => {
	const server = await mockApi(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/books');

	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await sidebar.getByRole('link', { name: 'Collections', exact: true }).click();
	await expect(page).toHaveURL('/shelves');
	const main = page.getByRole('main');
	await expect(main.getByRole('heading', { name: 'All Collections', level: 1 })).toHaveClass('sr-only');
	await expect(main.getByRole('button', { name: 'Create Collection' })).toHaveCount(0);
	await expect(main.getByLabel('Collection Name')).toHaveCount(0);

	const create = main.getByRole('button', { name: 'New Collection', exact: true });
	await create.click();
	const creator = page.getByRole('dialog', { name: 'Create Collection' });
	const name = creator.getByLabel('Collection Name');
	await expect(name).toBeFocused();
	await expect(creator.getByLabel('Shared', { exact: true })).toHaveCount(0);
	await creator.getByRole('button', { name: 'Create Collection' }).click();
	await expect(name).toHaveAttribute('aria-invalid', 'true');
	await expect(creator.getByRole('alert')).toContainText('Enter a collection name.');
	expect(server.requests).toHaveLength(0);

	await name.fill('Duplicate');
	await creator.getByRole('button', { name: 'Create Collection' }).click();
	await expect(creator.getByRole('alert')).toContainText('A collection with this name already exists.');
	await name.fill('  New reading  ');
	await creator.getByLabel('Description (Optional)').fill('  Notes  ');
	await creator.getByRole('button', { name: 'Create Collection' }).click();
	await expect(creator).toHaveCount(0);
	await expect(create).toBeFocused();
	expect(server.requests.at(-1)).toEqual({
		kind: 'private', name: 'New reading', description: '  Notes  '
	});
	const receipt = page.getByTestId('toast').filter({ hasText: 'Collection created.' });
	await expect(receipt).toBeVisible();
	await expect(receipt.getByRole('button', { name: 'Manage Collection' })).toBeVisible();
	await expect(main.locator('ul.book-grid').getByRole('link', { name: 'New reading', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('link', { name: /New reading/ })).toHaveCount(0);

	await page.route(
		(url) => ['/api/v1/shelves/22', '/api/v1/shelves/22/books'].includes(url.pathname),
		(route) => route.fulfill({
			json: route.request().url().includes('/books')
				? { items: [], next_cursor: null }
				: { shelf: shelf(22, 'Reading list') }
		})
	);
	await create.click();
	const secondCreator = page.getByRole('dialog', { name: 'Create Collection' });
	await secondCreator.getByLabel('Collection Name').fill('Reading list');
	await secondCreator.getByRole('button', { name: 'Create Collection' }).click();
	await expect(secondCreator).toHaveCount(0);
	await expect(page.getByTestId('toast')).toHaveCount(1);
	await expect(receipt.getByRole('button', { name: 'Manage Collection' })).toBeVisible();
	await receipt.getByRole('button', { name: 'Manage Collection' }).click();
	await expect(page).toHaveURL('/shelves/22?manage=1');
});

test('mobile administrator drawer lists the flat menu and the page toolbar keeps dialog focus', async ({ page }) => {
	const { promise: pendingCreate, resolve } = Promise.withResolvers<void>();
	const releaseCreate: () => void = resolve;
	page.on('close', releaseCreate);
	const server = await mockApi(page, { role: 'admin', beforeCreate: () => pendingCreate });
	await page.setViewportSize({ width: 320, height: 720 });
	await page.goto('/shelves');
	const toggle = page.getByRole('button', { name: 'Open navigation menu' });
	await toggle.click();
	const drawer = page.getByRole('dialog', { name: 'Sidebar' });
	const manage = drawer.getByRole('link', { name: 'Collections', exact: true });
	await expect(manage).toBeVisible();
	await expect(drawer.getByRole('link', { name: /Weekend reads/ })).toHaveCount(0);
	await expect(drawer.locator('[data-slot="sidebar-collections"]').getByRole('link')).toHaveCount(1);
	await page.keyboard.press('Escape');
	await expect(drawer).toBeHidden();
	await expect(toggle).toBeFocused();

	const create = page.getByRole('main').getByRole('button', { name: 'New Collection', exact: true });
	await create.click();

	let creator = page.getByRole('dialog', { name: 'Create Collection' });
	await expect(creator.getByLabel('Collection Name')).toBeFocused();
	for (let i = 0; i < 12; i++) {
		await page.keyboard.press('Tab');
		expect(await creator.evaluate((node) => node.contains(document.activeElement))).toBe(true);
	}
	for (let i = 0; i < 12; i++) {
		await page.keyboard.press('Shift+Tab');
		expect(await creator.evaluate((node) => node.contains(document.activeElement))).toBe(true);
	}
	await page.keyboard.press('Escape');
	await expect(creator).toHaveCount(0);
	await expect(create).toBeFocused();

	await create.click();
	creator = page.getByRole('dialog', { name: 'Create Collection' });
	await creator.getByLabel('Collection Name').fill('Private recommendations');
	await expect(creator.getByLabel('Shared', { exact: true })).toHaveCount(0);
	await expect(creator.getByRole('group', { name: 'Visibility', exact: true })).toHaveCount(0);
	await creator.getByRole('button', { name: 'Create Collection' }).click();
	try {
		await expect(creator.getByRole('button', { name: 'Creating collection…' })).toBeDisabled();
		await page.keyboard.press('Escape');
		await expect(creator).toBeVisible();
	} finally {
		releaseCreate();
	}
	await expect(creator).toHaveCount(0);
	expect(server.requests).toEqual([{
		kind: 'private', name: 'Private recommendations', description: null
	}]);
	await expect(create).toBeFocused();
	await expect(page.getByRole('main').locator('ul.book-grid').getByRole('link', { name: 'Private recommendations', exact: true })).toBeVisible();
	expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
});

test('the Collections destination stays usable when the shelf list fails', async ({ page }) => {
	await mockApi(page, { failSystem: true });
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/books');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await expect(sidebar.getByRole('alert')).toHaveCount(0);
	const manage = sidebar.getByRole('link', { name: 'Collections', exact: true });
	await expect(manage).toBeVisible();
	await manage.click();
	await expect(page).toHaveURL('/shelves');
	const main = page.getByRole('main');
	await expect(main.getByRole('alert')).toContainText('The collection request failed.');
	await expect(main.getByRole('heading', { name: 'All Collections', level: 1 })).toHaveClass('sr-only');
});

test('the flat menu fits a short mobile drawer and closes on navigation', async ({ page }) => {
	await mockApi(page, { role: 'admin' });
	await page.setViewportSize({ width: 320, height: 480 });
	await page.goto('/books');
	await page.getByRole('button', { name: 'Open navigation menu' }).click();
	const drawer = page.getByRole('dialog', { name: 'Sidebar' });
	const manage = drawer.getByRole('link', { name: 'Collections', exact: true });
	await expect(manage).toBeInViewport();
	await expect(drawer.locator('[data-slot="sidebar-collections"]').getByRole('link')).toHaveCount(1);
	await manage.click();
	await expect(page).toHaveURL('/shelves');
	await expect(drawer).toBeHidden();
});

test('the Chinese menu points at the collections index', async ({ page }) => {
	await mockApi(page, { role: 'admin', locale: 'zh' });
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/zh/shelves');
	const sidebar = page.getByRole('navigation', { name: '主导航' });
	await expect(sidebar.getByRole('link', { name: '合集', exact: true })).toHaveAttribute('aria-current', 'page');
	await expect(page.getByRole('main').getByRole('button', { name: '新建合集', exact: true })).toBeVisible();
});
