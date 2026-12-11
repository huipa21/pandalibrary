import { expect, test, type Locator, type Page } from '@playwright/test';

test.use({ serviceWorkers: 'block' });

const timestamp = '2026-11-12T00:00:00Z';
const libraries = [
	{ id: 1, name: 'Fiction', icon: 'star', slug: 'fiction', visible_book_count: 7, created_at: timestamp, updated_at: timestamp },
	{ id: 2, name: 'History', slug: 'history', visible_book_count: 2, created_at: timestamp, updated_at: timestamp }
];
const displayBook = {
	id: 21, library_id: 1, title: 'Display test', sort_title: 'Display test', subtitle: null,
	description: null, language: 'en', publisher: null, published_date: null, page_count: null,
	cover_url: null, cover_source: null, authors: [], series: null, tags: [], identifiers: [],
	files: [], field_sources: [], created_at: timestamp, updated_at: timestamp
};

async function expectPanelInViewport(page: Page, panel: Locator) {
	const width = await page.evaluate(() => document.documentElement.clientWidth);
	await expect.poll(async () => (await panel.boundingBox())?.x ?? -1).toBeGreaterThanOrEqual(0);
	await expect.poll(async () => {
		const box = await panel.boundingBox();
		return box ? box.x + box.width : width + 1;
	}).toBeLessThanOrEqual(width);
	expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
}

async function mockLibraries(page: Page, role = 'admin', locale = 'en') {
	const requests: URL[] = [];
	const unexpected: string[] = [];
	await page.route((url) => url.pathname.startsWith('/api/v1/'), (route) => {
		const url = new URL(route.request().url());
		requests.push(url);
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/book-cover') return route.fulfill({ json: {
			version: 1,
			phone: { size: 120, spacing: 8 },
			tablet: { size: 160, spacing: 12 },
			small_screen: { size: 208, spacing: 20 },
			large_screen: { size: 240, spacing: 24 }
		} });

		const scope = Number(url.searchParams.get('library_id'));
		const shelf = (id: number, name: string, system_key: string | null = null) => ({
			id, name, icon: id === 11 ? 'pen' : '', kind: 'private', mode: system_key ? 'system' : 'manual', system_key,
			owner_id: 1, description: null, created_by: 1, visible_book_count: scope === 2 ? 1 : 3,
			created_at: timestamp, updated_at: timestamp
		});
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: {
			user: { id: 1, username: role, display_name: role, role, locale }
		} });
		if (path === '/version') return route.fulfill({ json: {
			version: 'test', commit: 'test', commit_date: timestamp, dirty: false, release: null
		} });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/messages/unread-count') return route.fulfill({ json: { unread: 0 } });
		if (path === '/wordbooks') return route.fulfill({ json: { wordbooks: [] } });
		if (path === '/admin/users') {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		if (path === '/libraries') return route.fulfill({ json: { items: libraries, next_cursor: null } });
		const libraryMatch = /^\/libraries\/(\d+)$/.exec(path);
		if (libraryMatch) return route.fulfill({ json: {
			library: libraries.find((library) => library.id === Number(libraryMatch[1]))
		} });
		if (path === '/shelves') return route.fulfill({ json: url.searchParams.has('cursor')
			? { items: [shelf(12, 'Second-page shelf')], next_cursor: null }
			: { items: [shelf(11, 'Weekend reads')], next_cursor: 'next-shelf-page' }
		});
		// Stats routes must win over the generic suffix match below: /stats/books ends in /books.
		if (path === '/stats/books') return route.fulfill({ json: {
			timezone: url.searchParams.get('timezone'), total_books: 0,
			added_over_time: [], publication_years: [], genres: [], languages: [], formats: [],
			page_counts: [], top_authors: [], largest_books: [], most_pages: []
		} });
		if (path === '/stats/reading') return route.fulfill({ json: {
			year: Number(url.searchParams.get('year')),
			timezone: url.searchParams.get('timezone'),
			daily: [], hours: [], books: { read: 0, read_and_reading: 0 }, completions: []
		} });
		if (path === '/stats/reading/recent') return route.fulfill({ json: {
			unit: 'month', anchor: url.searchParams.get('anchor'), from: '', to: '',
			timezone: url.searchParams.get('timezone'),
			summary: { active_seconds: 0, session_count: 0, books: 0, active_days: 0, avg_active_day_seconds: 0,
				previous: { active_seconds: 0, session_count: 0, books: 0, active_days: 0 } },
			books: [], daily: [], current: []
		} });
		if (path === '/stats/history') return route.fulfill({ json: {
			year: Number(url.searchParams.get('year')),
			timezone: url.searchParams.get('timezone'),
			items: [], next_cursor: null,
			summary: {
				books: 0, active_seconds: 0, session_count: 0, active_days: 0, months: []
			}
		} });
		if (path.endsWith('/books') || ['/books', '/authors', '/series', '/tags', '/me/book-states'].includes(path)) {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		if (path === '/shelves/11') return route.fulfill({ json: { shelf: shelf(11, 'Weekend reads') } });
		if (path === '/shelves/12') return route.fulfill({ json: { shelf: shelf(12, 'Second-page shelf') } });
		if (path.startsWith('/shelves/system/')) {
			const key = path.split('/').at(-1) ?? '';
			return route.fulfill({ json: { shelf: {
				key, name: key, mode: key === 'favorites' ? 'manual' : 'automatic',
				shelf_id: key === 'favorites' ? 13 : null, visible_book_count: scope === 2 ? 1 : 3
			} } });
		}
		if (path === '/books/count') return route.fulfill({ json: { count: 9 } });
		if (path === '/me/notes') {
			return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		}
		unexpected.push(`${route.request().method()} ${path}`);
		return route.fulfill({ status: 404, json: { title: 'Unexpected request', status: 404 } });
	});
	return { requests, unexpected };
}

async function mockSystemLibraries(page: Page) {
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [
		{ id: 1, name: 'Public Library', slug: 'public', icon: '', personal: false, visible_book_count: 7,
			created_at: timestamp, updated_at: timestamp },
		{ id: 2, name: 'Private Library', slug: 'private', icon: '', personal: true, visible_book_count: 2,
			created_at: timestamp, updated_at: timestamp }
	], next_cursor: null } }));
}

test('Collections is a disclosure heading while sidebar libraries show only the two system libraries', async ({ page }) => {
	const { requests, unexpected } = await mockLibraries(page);
	await mockSystemLibraries(page);
	await page.goto('/library/1');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	const libraries = sidebar.getByRole('region', { name: 'Libraries', exact: true });
	await expect(libraries.getByRole('heading')).toHaveCount(1);
	await expect(libraries.getByRole('heading')).toHaveText('Libraries');
	await expect(libraries.getByRole('button')).toHaveCount(0);
	await expect(libraries.getByRole('link')).toHaveCount(2);
	const publicLibrary = libraries.getByRole('link', { name: /^Public Library/ });
	const privateLibrary = libraries.getByRole('link', { name: /^Private Library/ });
	await expect(publicLibrary).toHaveAttribute('href', '/library/1');
	await expect(publicLibrary.locator('svg')).toHaveAttribute('data-icon', 'globe');
	await expect(privateLibrary).toHaveAttribute('href', '/library/2');
	await expect(privateLibrary.locator('svg')).toHaveAttribute('data-icon', 'lock');
	const collections = sidebar.getByRole('heading', { name: 'Collections', exact: true });
	await expect(collections.getByRole('button', { name: 'Collections', exact: true })).toHaveAttribute('aria-expanded', 'true');
	await expect(collections).toHaveText('Collections');
	await expect(sidebar.getByRole('button', { name: 'Show more', exact: true })).toHaveCount(0);
	await expect(publicLibrary).toBeVisible();
	await expect(privateLibrary).toBeVisible();
	await expect(sidebar.getByRole('link', { name: /^Weekend reads/ })).toBeVisible();
	await expect(sidebar.locator('a[href="/books"]')).toHaveCount(0);
	await publicLibrary.click();
	await expect(page).toHaveURL('/library/1');
	await expect(publicLibrary).toHaveAttribute('aria-current', 'page');
	const secondPage = sidebar.getByRole('link', { name: /Second-page shelf/ });
	await expect(secondPage).toHaveAttribute('href', '/shelves/12');
	await secondPage.click();
	await expect(page).toHaveURL('/shelves/12');
	await expect(page.getByRole('main').getByRole('heading', { name: 'Second-page shelf', level: 1, exact: true })).toBeAttached();
	await expect.poll(() => requests.some((url) =>
		url.pathname.endsWith('/shelves/12/books') && !url.searchParams.has('library_id')
	)).toBe(true);
	await expect(sidebar.getByRole('button', { name: 'New collection', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('menuitem')).toHaveCount(0);
	const allCollections = sidebar.getByRole('link', { name: 'All Collections', exact: true });
	await expect(allCollections).toHaveAttribute('href', '/shelves');
	await allCollections.click();
	await expect(page).toHaveURL('/shelves');
	await expect(sidebar.getByRole('link', { name: /^Weekend reads/ })).not.toHaveAttribute('aria-current', 'page');
	await publicLibrary.click();
	await expect(page).toHaveURL('/library/1');
	await expect(sidebar.getByRole('link', { name: /Weekend reads/ })).toBeVisible();
	expect(requests.filter((url) => url.pathname.endsWith('/shelves')).every((url) => !url.searchParams.has('library_id'))).toBe(true);
	expect(unexpected).toEqual([]);
});

for (const width of [1280, 390]) {
	test(`Sidebar shows only Public Library and Private Library with distinct icons at ${width}px`, async ({ page }) => {
		const { unexpected } = await mockLibraries(page);
		await mockSystemLibraries(page);
		await page.setViewportSize({ width, height: 900 });
		await page.goto('/library/1');
		if (width < 1024) await page.getByRole('button', { name: 'Open navigation menu', exact: true }).click();
		const section = page.locator('[data-slot="sidebar-libraries"]');
		await expect(section.getByRole('link')).toHaveCount(2);
		await expect(section.getByRole('link', { name: /^Public Library/ })).toHaveAttribute('href', '/library/1');
		await expect(section.getByRole('link', { name: /^Private Library/ })).toHaveAttribute('href', '/library/2');
		await expect(section.getByRole('link', { name: /^Public Library/ }).locator('svg')).toHaveAttribute('data-icon', 'globe');
		await expect(section.getByRole('link', { name: /^Private Library/ }).locator('svg')).toHaveAttribute('data-icon', 'lock');
		await expect(section.getByRole('button')).toHaveCount(0);
		await expect(section.getByRole('link', { name: 'All Collections', exact: true })).toHaveCount(0);
		expect(unexpected).toEqual([]);
	});
}

test('Admin navigation replaces the sidebar menu and omits libraries', async ({ page }) => {
	const { unexpected } = await mockLibraries(page);
	await page.route('**/api/v1/admin/users?*', (route) =>
		route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.goto('/admin/users');
	const adminNav = page.getByRole('navigation', { name: 'Administration sections' });
	await expect(adminNav.getByRole('link', { name: 'Users', exact: true })).toHaveAttribute('aria-current', 'page');
	await expect(adminNav.locator('a[href^="/admin/libraries"]')).toHaveCount(0);
	await expect(adminNav.getByRole('link', { name: 'Exit Admin', exact: true })).toHaveAttribute('href', '/');
	await expect(page.getByRole('navigation', { name: 'Main navigation' })).toHaveCount(0);
	expect(unexpected).toEqual([]);
});

test('navigation and popup items lead with icons, system libraries use distinct semantic icons', async ({ page }) => {
	const { unexpected } = await mockLibraries(page);
	await mockSystemLibraries(page);
	await page.goto('/library/1');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await expect(sidebar.locator('a[href="/library/1"] > svg').first()).toHaveAttribute('data-icon', 'globe');
	await expect(sidebar.locator('a[href="/library/2"] > svg').first()).toHaveAttribute('data-icon', 'lock');
	await expect(sidebar.locator('a[href="/shelves/11"] > svg').first()).toHaveAttribute('data-icon', 'pen');
	await expect(sidebar.locator('a[href="/others"] > svg').first()).toHaveAttribute('data-icon', 'notebook');
	await expect(sidebar.locator('a[href="/shelves/12"] > svg').first()).toHaveAttribute('data-icon', 'folder');
	for (const link of await sidebar.locator('.shell-link').all()) {
		await expect(link.locator(':scope > svg:first-child')).toBeVisible();
	}
	for (const label of ['Account Menu']) {
		await page.getByRole('button', { name: label, exact: true }).click();
		const items = page.getByRole('menuitem');
		expect(await items.count()).toBeGreaterThan(0);
		for (const item of await items.all()) {
			await expect(item.locator(':scope > svg:first-child')).toBeVisible();
		}
		await page.keyboard.press('Escape');
	}
	await page.getByRole('button', { name: 'Language', exact: true }).click();
	await expect(page.getByRole('option').first()).toBeVisible();
	await expect(page.locator('.language-option:not(:has(svg))')).toHaveCount(0);
	await page.keyboard.press('Escape');
	await page.reload();
	await expect(sidebar.locator('a[href="/library/1"] > svg').first()).toHaveAttribute('data-icon', 'globe');
	await expect(sidebar.locator('a[href="/library/2"] > svg').first()).toHaveAttribute('data-icon', 'lock');
	expect(unexpected).toEqual([]);
});

test('direct scoped shelf links restore the library on mobile', async ({ page }) => {
	const { requests, unexpected } = await mockLibraries(page, 'user');
	await mockSystemLibraries(page);
	await page.setViewportSize({ width: 390, height: 844 });
	await page.goto('/shelves/11?library_id=2');
	await page.getByRole('button', { name: 'Open navigation menu' }).first().click();
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	await expect(sidebar.getByRole('link', { name: 'Private Library 2', exact: true })).toBeVisible();
	await expect(sidebar.getByRole('link', { name: /Weekend reads/ })).toContainText('3');
	expect(requests.some((url) =>
		url.pathname.endsWith('/shelves/11/books') && url.searchParams.get('library_id') === '2'
	)).toBe(true);
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Account Menu', exact: true }).click();
	await expect(page.getByRole('menuitem', { name: 'Admin Panel', exact: true })).toHaveCount(0);
	expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
	expect(unexpected).toEqual([]);
});

test('dashboard tabs open Overview, Reading, Books and Annotations with Dashboard highlighted', async ({ page }) => {
	const { unexpected } = await mockLibraries(page);
	await page.goto('/stats/books');
	const sidebar = page.getByRole('navigation', { name: 'Main navigation' });
	const dashboard = sidebar.getByRole('link', { name: 'Dashboard', exact: true });
	await expect(dashboard).toHaveAttribute('aria-current', 'page');
	const tabs = page.getByRole('navigation', { name: 'Dashboard Sections' });
	for (const [label, path, heading] of [
		['Overview', '/', 'Overview'],
		['Reading', '/stats/reading', 'Reading'],
		['Books', '/stats/books', 'Books'],
		['Annotations', '/notes', 'Annotations']
	]) {
		const tab = tabs.getByRole('link', { name: new RegExp(`^${label}`) });
		await tab.click();
		await expect(page).toHaveURL(path);
		await expect(tab).toHaveAttribute('aria-current', 'page');
		await expect(page.getByRole('main').getByRole('heading', { name: heading, level: 1, exact: true })).toBeAttached();
		await expect(dashboard).toHaveAttribute('aria-current', 'page');
	}
	expect(unexpected.filter((entry) => !entry.startsWith('GET /stats/') && entry !== 'GET /me/notes')).toEqual([]);
});

test('shared display controls change cover width and spacing and persist across views', async ({ page }) => {
	const { unexpected } = await mockLibraries(page);
	await page.route('**/api/v1/books?*', (route) => route.fulfill({ json: { items: [displayBook], next_cursor: null } }));
	await page.route('**/api/v1/shelves/11/books?*', (route) => route.fulfill({ json: { items: [displayBook], next_cursor: null } }));
	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.book-display', JSON.stringify({ size: 200, spacing: 30 }));
	});
	await page.goto('/library/1');
	const main = page.getByRole('main');
	const grid = main.locator('.book-grid-configurable');
	await expect(grid.locator(':scope > li')).toHaveCount(1);
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '200px');
	await expect(grid).toHaveCSS('column-gap', '30px');
	await page.reload();
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '200px');
	await expect(grid).toHaveCSS('column-gap', '30px');
	await page.goto('/shelves/11');
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '200px');
	await expect(grid).toHaveCSS('column-gap', '30px');
	await page.goto('/books');
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '200px');
	expect(unexpected).toEqual([]);
});

test('library cover-size control picks presets, persists, and stays out of other views', async ({ page }) => {
	const { unexpected } = await mockLibraries(page);
	await page.route('**/api/v1/books?*', (route) => route.fulfill({ json: { items: [displayBook], next_cursor: null } }));
	await page.goto('/library/1');
	const main = page.getByRole('main');
	const grid = main.locator('.book-grid-configurable');
	const control = main.getByRole('button', { name: 'Cover Size', exact: true });
	await expect(control).toHaveCount(1);
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '208px');

	await control.click();
	await expect(main.getByRole('listbox', { name: 'Cover Size', exact: true })).toBeVisible();
	await main.getByRole('option', { name: /Large/ }).click();
	await expect(main.getByRole('listbox', { name: 'Cover Size', exact: true })).toHaveCount(0);
	await expect(control).toHaveAttribute('data-cover-preset', 'large');
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '240px');
	await expect(grid).toHaveCSS('column-gap', '24px');
	await expect.poll(() => page.evaluate(() => {
		const saved = JSON.parse(localStorage.getItem('pandalibrary.book-display') ?? '{}');
		return Object.values(saved.overrides ?? {});
	})).toEqual([{ size: 240, spacing: 24 }]);

	await page.reload();
	await expect(grid.locator(':scope > li')).toHaveCSS('width', '240px');
	await expect(main.getByRole('button', { name: 'Cover Size', exact: true })).toHaveCount(1);
	await page.goto('/books');
	await expect(page.getByRole('main').getByRole('button', { name: 'Cover Size', exact: true })).toHaveCount(0);
	await page.goto('/authors');
	await expect(page.getByRole('main').getByRole('button', { name: 'Cover Size', exact: true })).toHaveCount(0);
	expect(unexpected).toEqual([]);
});

test('library and collection controls are left-aligned without repeated headings', async ({ page }) => {
	test.setTimeout(90_000);
	const { unexpected } = await mockLibraries(page);
	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.book-display', JSON.stringify({ size: 160, spacing: 12 }));
	});
	await page.route((url) =>
		url.pathname === '/api/v1/books' ||
		/^\/api\/v1\/shelves\/(?:11|12|system\/unshelved)\/books$/.test(url.pathname),
		(route) => route.fulfill({ json: { items: [displayBook], next_cursor: null } })
	);
	const destinations = [
		{ path: '/library/1', title: 'Fiction', type: 'library' },
		{ path: '/library/2', title: 'History', type: 'library' },
		{ path: '/shelves/11', title: 'Weekend reads', type: 'collection' },
		{ path: '/shelves/12', title: 'Second-page shelf', type: 'collection' },
		{ path: '/shelves/system/unshelved', title: 'Uncollected', type: 'system' }
	] as const;

	for (const width of [1440, 320]) {
		await page.setViewportSize({ width, height: 900 });
		for (const destination of destinations) {
			await page.goto(destination.path);
			const main = page.getByRole('main');
			await expect(main.getByRole('heading', { name: destination.title, level: 1, exact: true })).toHaveClass('sr-only');
			await expect(main.getByRole('link', { name: /Back to (libraries|collections)/ })).toHaveCount(0);
			await expect(main.getByRole('heading', { name: 'Books', level: 2, exact: true })).toHaveClass('sr-only');
			await expect(main.getByRole('button', { name: 'Edit Details' })).toHaveCount(0);
			await expect(main.getByRole('heading', { name: 'Add Books to this collection' })).toHaveCount(0);
			await expect(main.getByText(/\d+ visible books/)).toHaveCount(0);

			const grid = main.locator('ul.book-grid');
			await expect(grid.locator(':scope > li')).toHaveCount(1);
			await expect.poll(() => page.evaluate(() => {
				const saved = sessionStorage.getItem('pandalibrary.browse-context');
				return saved ? JSON.parse(saved).label : null;
			})).toBe(destination.title);
			// 预设按钮只在 library 页，设备覆盖由按钮/localStorage 管理。
			const settings = main.getByRole('button', { name: 'Cover Size', exact: true });
			await expect(settings).toHaveCount(destination.type === 'library' ? 1 : 0);
			const viewSwitch = main.getByRole('button', { name: 'Switch to list view', exact: true });
			const filtersButton = main.getByRole('button', { name: /^Filters/ });
			const controls = [
				filtersButton,
				main.getByRole('combobox', { name: 'Sort', exact: true }),
				viewSwitch,
				...(destination.type === 'library' ? [settings] : [])
			];
			const gridBox = await grid.boundingBox();
			expect(gridBox).not.toBeNull();
			const boxes = await Promise.all(controls.map((control) => control.boundingBox()));
			for (const box of boxes) {
				expect(box).not.toBeNull();
				expect(box!.x).toBeGreaterThanOrEqual(gridBox!.x - 1);
				expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
			}
			// The Filters trigger opens the row at the grid's left edge; sort, view and actions sit right.
			expect(Math.abs(boxes[0]!.x - gridBox!.x)).toBeLessThanOrEqual(1);
			if (width === 1440) {
				const baseline = boxes[0]!.y + boxes[0]!.height;
				for (const box of boxes) {
					expect(Math.abs(box!.y + box!.height - baseline)).toBeLessThanOrEqual(1);
				}
				for (let index = 2; index < boxes.length; index += 1) {
					const gap = boxes[index]!.x - boxes[index - 1]!.x - boxes[index - 1]!.width;
					expect(gap).toBeGreaterThanOrEqual(0);
					expect(gap).toBeLessThanOrEqual(13);
				}
				expect(boxes[1]!.x - boxes[0]!.x).toBeGreaterThan(boxes[0]!.width);
			}
			// Facets live in the popover and stay inside the viewport at every width.
			await filtersButton.click();
			for (const name of ['Author', 'Series', 'Tag']) {
				const box = await main.getByRole('combobox', { name, exact: true }).boundingBox();
				expect(box).not.toBeNull();
				expect(box!.x).toBeGreaterThanOrEqual(0);
				expect(box!.x + box!.width).toBeLessThanOrEqual(width + 1);
			}
			await page.keyboard.press('Escape');
			await expect(main.locator('#filter-author')).toHaveCount(0);
			expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);

			await viewSwitch.click();
			await expect(main.getByRole('button', { name: 'Switch to grid view', exact: true })).toBeVisible();
			await main.getByRole('button', { name: 'Switch to grid view', exact: true }).click();
			if (destination.type === 'library') {
				const before = await grid.evaluate((element) => getComputedStyle(element).getPropertyValue('--book-cover-size').trim());
				await settings.click();
				const target = (await settings.getAttribute('data-cover-preset')) === 'small' ? 'Large' : 'Small';
				await main.getByRole('option', { name: new RegExp(target) }).click();
				await expect(settings).toHaveAttribute('data-cover-preset', target.toLowerCase());
				await expect.poll(() => grid.evaluate((element) => getComputedStyle(element).getPropertyValue('--book-cover-size').trim())).not.toBe(before);
				await expect(grid.locator(':scope > li')).toHaveCount(1);
			}
			expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
		}
	}
	expect(unexpected).toEqual([]);
});

test('collections and system collections apply catalog filters, sorting, paging, and scoped clearing', async ({ page }) => {
	test.setTimeout(90_000);
	const { requests, unexpected } = await mockLibraries(page);
	const bookURLs: URL[] = [];
	const items = [
		{ ...displayBook, id: 21, title: 'First book', sort_title: 'first book' },
		{ ...displayBook, id: 22, title: 'Second book', sort_title: 'second book' }
	];
	await page.route((url) => /^\/api\/v1\/(?:authors|series|tags)$/.test(url.pathname), (route) => {
		const kind = new URL(route.request().url()).pathname.split('/').at(-1);
		const entity = kind === 'authors' ? { id: 4, name: 'Writer' }
			: kind === 'series' ? { id: 8, name: 'Saga' } : { id: 9, name: 'Adventure' };
		return route.fulfill({ json: { items: [{ ...entity, visible_book_count: 2 }], next_cursor: null } });
	});
	await page.route((url) => /^\/api\/v1\/shelves\/(?:11|12|system\/unshelved)\/books$/.test(url.pathname), (route) => {
		const url = new URL(route.request().url());
		bookURLs.push(url);
		const matches = url.searchParams.get('tag_id') === '9' ? items.slice(0, 1) : items;
		const ordered = url.searchParams.get('sort') === 'added' ? matches.toReversed() : matches;
		const offset = url.searchParams.has('cursor') ? 1 : 0;
		return route.fulfill({ json: {
			items: ordered.slice(offset, offset + 1),
			next_cursor: offset === 0 && ordered.length > 1 ? 'next/+page' : null
		} });
	});
	for (const destination of [
		{ path: '/shelves/11?library_id=2', api: '/api/v1/shelves/11', library: '2' },
		{ path: '/shelves/12', api: '/api/v1/shelves/12', library: null },
		{ path: '/shelves/system/unshelved?library_id=2', api: '/api/v1/shelves/system/unshelved', library: '2' }
	]) {
		await page.goto(destination.path);
		const main = page.getByRole('main');
		const filtersButton = main.getByRole('button', { name: /^Filters/ });
		const openFilters = async () => {
			if (await main.locator('#filter-author').count() === 0) await filtersButton.click();
		};
		await expect(main.getByTitle('First book', { exact: true })).toBeVisible();
		await openFilters();
		await expect(main.getByRole('combobox', { name: 'Author', exact: true })).toBeEnabled();
		const metadataCount = requests.filter((url) => url.pathname === destination.api).length;
		const latest = () => bookURLs.filter((url) => url.pathname === `${destination.api}/books`).at(-1);

		await main.getByRole('button', { name: 'Load More Books', exact: true }).click();
		await expect(main.getByTitle('Second book', { exact: true })).toBeVisible();
		expect(latest()?.searchParams.get('cursor')).toBe('next/+page');
		await openFilters();
		await main.getByRole('combobox', { name: 'Author', exact: true }).selectOption('4');
		await expect.poll(() => latest()?.searchParams.get('author_id')).toBe('4');
		await main.getByRole('combobox', { name: 'Series', exact: true }).selectOption('8');
		await expect.poll(() => latest()?.searchParams.get('series_id')).toBe('8');
		await main.getByRole('combobox', { name: 'Tag', exact: true }).selectOption('9');
		await expect.poll(() => latest()?.searchParams.get('tag_id')).toBe('9');
		await expect(main.getByTitle('First book', { exact: true })).toBeVisible();
		await expect(main.getByTitle('Second book', { exact: true })).toHaveCount(0);
		await main.getByRole('combobox', { name: 'Sort', exact: true }).selectOption('series');
		await expect.poll(() => latest()?.searchParams.get('sort')).toBe('series');
		await main.getByRole('combobox', { name: 'Sort', exact: true }).selectOption('added');
		await expect.poll(() => latest()?.searchParams.get('sort')).toBe('added');
		expect(latest()?.searchParams.get('library_id')).toBe(destination.library);
		expect(latest()?.searchParams.has('cursor')).toBe(false);
		expect(requests.filter((url) => url.pathname === destination.api)).toHaveLength(metadataCount);

		await main.getByRole('button', { name: 'Clear filters', exact: true }).click();
		await openFilters();
		await expect(main.getByRole('combobox', { name: 'Author', exact: true })).toHaveValue('');
		await expect(main.getByRole('combobox', { name: 'Series', exact: true })).toHaveValue('');
		await expect(main.getByRole('combobox', { name: 'Tag', exact: true })).toHaveValue('');
		await expect(main.getByRole('combobox', { name: 'Sort', exact: true })).toHaveValue('title');
		await expect.poll(() => latest()?.searchParams.get('sort')).toBe('title');
		expect(new URL(page.url()).searchParams.get('library_id')).toBe(destination.library);
		expect(latest()?.searchParams.get('library_id')).toBe(destination.library);
		expect(latest()?.searchParams.has('author_id')).toBe(false);
	}
	expect(unexpected).toEqual([]);
});

test('a stale collection page can be reloaded from the beginning', async ({ page }) => {
	await mockLibraries(page);
	const queries: URLSearchParams[] = [];
	await page.route('**/api/v1/shelves/11/books?*', (route) => {
		const params = new URL(route.request().url()).searchParams;
		queries.push(params);
		if (params.has('cursor')) {
			return route.fulfill({ status: 400, contentType: 'application/problem+json', json: { status: 400 } });
		}
		return route.fulfill({ json: { items: [displayBook], next_cursor: 'stale' } });
	});
	await page.goto('/shelves/11?library_id=2');
	const main = page.getByRole('main');
	await main.getByRole('button', { name: 'Load More Books' }).click();
	const alert = main.getByRole('alert');
	await expect(alert).toContainText('This collection changed while you were browsing.');
	await alert.getByRole('button', { name: 'Try again' }).click();
	await expect(main.getByTitle('Display test', { exact: true })).toBeVisible();
	await expect(alert).toHaveCount(0);
	expect(queries.at(-1)?.has('cursor')).toBe(false);
	expect(queries.at(-1)?.get('library_id')).toBe('2');
});

test('changing collection filters while another page loads starts a fresh pageable result', async ({ page }) => {
	await mockLibraries(page);
	await page.route('**/api/v1/authors?*', (route) => route.fulfill({ json: {
		items: [{ id: 4, name: 'Writer', visible_book_count: 2 }], next_cursor: null
	} }));
	const { promise: slow, resolve: resolveSlow } = Promise.withResolvers<void>();
	const releaseSlow: () => void = resolveSlow;
	page.on('close', releaseSlow);
	const { promise: started, resolve: resolveStarted } = Promise.withResolvers<void>();
	const markStarted: () => void = resolveStarted;
	await page.route('**/api/v1/shelves/11/books?*', async (route) => {
		const params = new URL(route.request().url()).searchParams;
		if (params.get('cursor') === 'slow') {
			markStarted();
			await slow;
			return route.fulfill({ json: { items: [{ ...displayBook, id: 22, title: 'Old page' }], next_cursor: null } });
		}
		if (params.get('author_id') === '4') {
			return route.fulfill({ json: {
				items: [{ ...displayBook, id: params.has('cursor') ? 24 : 23, title: params.has('cursor') ? 'Filtered second' : 'Filtered first' }],
				next_cursor: params.has('cursor') ? null : 'fresh'
			} });
		}
		return route.fulfill({ json: { items: [displayBook], next_cursor: 'slow' } });
	});
	try {
		await page.goto('/shelves/11');
		const main = page.getByRole('main');
		await main.getByRole('button', { name: 'Load More Books' }).click();
		await started;
		await main.getByRole('combobox', { name: 'Author', exact: true }).selectOption('4');
		await expect(main.getByTitle('Filtered first', { exact: true })).toBeVisible();
		const loadMore = main.getByRole('button', { name: 'Load More Books' });
		await expect(loadMore).toBeEnabled();
		releaseSlow();
		await loadMore.click();
		await expect(main.getByTitle('Filtered second', { exact: true })).toBeVisible();
		await expect(main.getByTitle('Old page', { exact: true })).toHaveCount(0);
	} finally {
		releaseSlow();
	}
});

test('collection settings have an icon-only Back link to All Collections', async ({ page }) => {
	await mockLibraries(page);
	await page.goto('/shelves/11?library_id=2&author_id=4&manage=1');
	await expect(page.getByRole('main').getByLabel('Name', { exact: true })).toHaveValue('Weekend reads');
	expect(new URL(page.url()).searchParams.get('library_id')).toBe('2');
	expect(new URL(page.url()).searchParams.get('author_id')).toBe('4');
	const back = page.getByRole('main').getByRole('link', { name: 'Back to Collections' });
	await expect(back).toHaveText('');
	await expect(back.locator('svg')).toHaveAttribute('data-icon', 'arrow-left');
	await back.click();
	await expect(page).toHaveURL('/shelves');
	await expect(page.getByRole('main').getByRole('heading', { name: 'All Collections', level: 2, exact: true })).toBeVisible();
});

test('failed library and collection pages keep retry without back links', async ({ page }) => {
	await mockLibraries(page);
	for (const path of ['/library/invalid', '/shelves/invalid']) {
		await page.goto(path);
		const main = page.getByRole('main');
		await expect(main.getByRole('alert')).toBeVisible();
		await expect(main.getByRole('button', { name: 'Try again' })).toBeVisible();
		await expect(main.getByRole('link', { name: /Back to (libraries|collections)/ })).toHaveCount(0);
	}
});

test('invalid library scope shows an error rather than unscoped shelf books', async ({ page }) => {
	const { requests } = await mockLibraries(page);
	for (const path of ['/shelves/11', '/shelves/system/unshelved']) {
		await page.goto(`${path}?library_id=invalid`);
		await expect(page.getByRole('main').getByRole('alert')).toBeVisible();
		expect(requests.some((url) => url.pathname.endsWith(`${path}/books`))).toBe(false);
	}
});
