import { expect, test, type Page, type Route } from '@playwright/test';

test.use({ serviceWorkers: 'block' });

type Shelf = {
	id: number;
	kind: 'private';
	owner_id: number | null;
	name: string;
	description: string | null;
	created_by: number;
	visible_book_count: number;
	created_at: string;
	updated_at: string;
	system_key: string | null;
};

const timestamp = '2026-11-04T00:00:00Z';
const book = (id: number, title: string) => ({
	id, library_id: 1, title, sort_title: title, subtitle: null, description: null, language: null,
	publisher: null, published_date: null, page_count: null, cover_url: null, cover_source: null,
	authors: [], series: null, tags: [], identifiers: [], field_sources: [],
	files: [
		{ id: 11, format: 'epub', size_bytes: 10, download_url: `/api/v1/books/${id}/files/11?v=${'a'.repeat(64)}` },
		{ id: 12, format: 'pdf', size_bytes: 10, download_url: `/api/v1/books/${id}/files/12?v=${'b'.repeat(64)}` }
	],
	created_at: timestamp, updated_at: timestamp
});
const shelf = (id: number, name: string): Shelf => ({
	id, kind: 'private', owner_id: 1, name, description: null, created_by: 1, visible_book_count: 0,
	created_at: timestamp, updated_at: timestamp, system_key: id === 7 ? 'favorites' : null
});

interface ServerState {
	account: number;
	locale: 'en' | 'zh';
	shelves: Map<number, Shelf>;
	hidden: Set<number>;
	feedFailure: Set<string>;
	moreFailure: Set<string>;
	feedRequests: Array<{ section: string; cursor: string | null }>;
	shelfRequests: Array<string | null>;
	paginateShelves: boolean;
	progressFile: number | null;
}

function state(): ServerState {
	return {
		account: 1, locale: 'en',
		shelves: new Map([[7, shelf(7, 'Server favorites')], [8, shelf(8, 'Evening picks')]]),
		hidden: new Set(), feedFailure: new Set(), moreFailure: new Set(), feedRequests: [],
		shelfRequests: [], paginateShelves: false,
		progressFile: 12
	};
}

function problem(route: Route, status: number) {
	return route.fulfill({
		status, contentType: 'application/problem+json',
		body: JSON.stringify({ status, title: 'Request failed' })
	});
}

async function mockApi(page: Page, server: ServerState) {
	await page.route((url) => url.pathname.startsWith('/api/v1/'), async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		const method = request.method();

		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: { user: {
			id: server.account, username: `reader${server.account}`, display_name: '', role: 'user', locale: server.locale
		} } });
		if (path === '/sync/pull') {
			const cursor = Number(url.searchParams.get('cursor') ?? 0);
			return route.fulfill({ json: {
				cursor, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
			} });
		}
		if (path === '/sync/push' && method === 'POST') {
			const body = request.postDataJSON() as { mutations: unknown[] };
			const results = body.mutations.map((_, index) => ({ index, status: 'applied' }));
			return route.fulfill({ json: { results } });
		}
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/me/book-states') return route.fulfill({ json: { items: [{
			book_id: 21, status: 'reading', percentage: 0.4, book_file_id: 12, updated_at: timestamp
		}] } });
		if (path === '/shelves' && method === 'GET') {
			const cursor = url.searchParams.get('cursor');
			server.shelfRequests.push(cursor);
			const shelves = [...server.shelves.values()].filter((item) => !server.hidden.has(item.id));
			return route.fulfill({ json: {
				items: server.paginateShelves ? (cursor ? shelves.filter((item) => item.id !== 7) : shelves.filter((item) => item.id === 7)) : shelves,
				next_cursor: server.paginateShelves && !cursor ? 'shelves/+cursor=' : null
			} });
		}
		if (path === '/shelves' && method === 'POST') {
			const body = request.postDataJSON() as { name: string };
			const created = shelf(20, body.name);
			server.shelves.set(created.id, created);
			return route.fulfill({ status: 201, json: { shelf: created } });
		}
		if (path.startsWith('/shelves/system/')) {
			return route.fulfill({ json: { shelf: shelf(7, 'Server favorites') } });
		}
		const shelfBooks = path.match(/^\/shelves\/(\d+)\/books$/);
		if (shelfBooks) {
			const id = Number(shelfBooks[1]);
			if (server.hidden.has(id)) return problem(route, 403);
			if (!server.shelves.has(id)) return problem(route, 404);
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		const shelfDetails = path.match(/^\/shelves\/(\d+)$/);
		if (shelfDetails) {
			const id = Number(shelfDetails[1]);
			const found = server.shelves.get(id);
			if (server.hidden.has(id)) return problem(route, 403);
			if (!found) return problem(route, 404);
			return route.fulfill({ json: { shelf: found } });
		}
		const feed = path.match(/^\/dashboard\/sections\/([^/]+)\/books$/);
		if (feed) {
			const section = feed[1];
			const cursor = url.searchParams.get('cursor');
			server.feedRequests.push({ section, cursor });
			if (server.feedFailure.has(section) || (cursor && server.moreFailure.has(section))) {
				return problem(route, 503);
			}
			if (section === 'continue_reading') {
				return route.fulfill({ json: cursor
					? { items: [book(21, 'First Book'), book(22, 'Second Book')], next_cursor: null }
					: { items: [book(21, 'First Book')], next_cursor: 'opaque/+cursor=' } });
			}
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		if (path === '/me/books/21') return route.fulfill({ json: {
			user_book: null, highlights: [], bookmarks: [], progress: {
				book_file_id: server.progressFile, source: 'web', locator: null, percentage: 0.4,
				device: 'Web', device_id: 'device', updated_at: timestamp, rev: 1
			}
		} });
		if (path === '/books/21') return route.fulfill({ json: { book: book(21, 'First Book') } });
		if (path === '/me/notes') return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		if (path === '/stats/books') return route.fulfill({ json: {
			timezone: url.searchParams.get('timezone'), total_books: 0,
			added_over_time: [], publication_years: [], genres: [], languages: [], formats: [],
			page_counts: [], top_authors: [], largest_books: [], most_pages: []
		} });
		if (path === '/stats/reading/heatmap') return route.fulfill({ json: {
			year: Number(url.searchParams.get('year')),
			timezone: url.searchParams.get('timezone'),
			daily: [], books: { read: 0, read_and_reading: 0 }
		} });
		if (path === '/stats/reading/section') return route.fulfill({ json: {
			year: Number(url.searchParams.get('year')), month: Number(url.searchParams.get('month') ?? 0),
			from: '', to: '', timezone: url.searchParams.get('timezone'),
			summary: { active_seconds: 0, session_count: 0, books: 0, active_days: 0, avg_active_day_seconds: 0,
				previous: { active_seconds: 0, session_count: 0, books: 0, active_days: 0 } },
			books: [], daily: [], weekdays: Array(7).fill(0), hours: Array(24).fill(0)
		} });
		return problem(route, 404);
	});
}

test('keeps feeds independent, pages with opaque cursors, and resumes the exact saved file', async ({ page }) => {
	const server = state();
	server.feedFailure.add('recently_added');
	server.moreFailure.add('continue_reading');
	await mockApi(page, server);
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	const recent = page.locator('[data-dashboard-section="recently_added"]');
	const read = page.locator('[data-dashboard-section="read"]');
	await expect(continuing.getByTitle('First Book', { exact: true })).toBeVisible();
	await expect(recent.getByRole('alert')).toContainText('Could not load books');
	await expect(read.getByText('No books in this section yet.')).toBeVisible();
	await continuing.getByRole('button', { name: 'Load More Books' }).click();
	await expect(continuing.getByRole('alert')).toContainText('Could not load more books');
	await expect(continuing.getByTitle('First Book', { exact: true })).toBeVisible();
	server.moreFailure.clear();
	await continuing.getByRole('button', { name: 'Load More Books' }).click();
	await expect(continuing.getByTitle('Second Book', { exact: true })).toBeVisible();
	await expect(continuing.getByTitle('First Book', { exact: true })).toHaveCount(1);
	expect(server.feedRequests.filter((item) => item.cursor).map((item) => item.cursor))
		.toEqual(['opaque/+cursor=', 'opaque/+cursor=']);
	server.feedFailure.clear();
	await recent.getByRole('button', { name: 'Retry' }).click();
	await expect(recent.getByText('No books in this section yet.')).toBeVisible();

	await expect(continuing.getByRole('button', { name: 'Resume reading' })).toHaveCount(0);
	const first = continuing.locator('li').filter({ has: page.getByTitle('First Book', { exact: true }) });
	await first.locator('div.cover-frame').hover();
	await first.getByRole('button', { name: 'Read First Book' }).click();
	await expect(page).toHaveURL('/read/21/12');
});

test('opens the first readable format when the saved file is missing', async ({ page }) => {
	const server = state();
	server.progressFile = null;
	await mockApi(page, server);
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	const first = continuing.locator('li').filter({ has: page.getByTitle('First Book', { exact: true }) });
	await first.locator('div.cover-frame').hover();
	await first.getByRole('button', { name: 'Read First Book' }).click();
	await expect(page).toHaveURL('/read/21/11');
});

test('renders cover-only tiles at the appearance width and spacing without clipping the lift', async ({ page }) => {
	await page.setViewportSize({ width: 1440, height: 900 });
	const server = state();
	await mockApi(page, server);
	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.book-display', JSON.stringify({ size: 160, spacing: 12 }));
	});
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	const scroller = continuing.getByRole('region');
	const tile = continuing.locator('li').filter({ has: page.getByTitle('First Book', { exact: true }) });
	await expect(tile).toBeVisible();
	expect((await tile.boundingBox())?.width).toBeCloseTo(160, 0);
	await expect(continuing.locator('.book-cover-row')).toHaveCSS('gap', '12px');
	await expect(tile.getByRole('button', { name: /^Resume/ })).toHaveCount(0);
	await expect(tile.getByRole('alert')).toHaveCount(0);

	const frame = tile.locator('div.cover-frame');
	await frame.hover();
	await expect.poll(() => frame.evaluate((node) => getComputedStyle(node).transform))
		.toBe('matrix(1, 0, 0, 1, 0, -4)');
	const frameBox = await frame.boundingBox();
	const scrollerBox = await scroller.boundingBox();
	expect(frameBox && scrollerBox && frameBox.y >= scrollerBox.y).toBe(true);
	expect(frameBox && scrollerBox && frameBox.y + frameBox.height <= scrollerBox.y + scrollerBox.height).toBe(true);
});

test('dashboard uses the remembered cover size without its own cover-size control', async ({ page }) => {
	await page.setViewportSize({ width: 375, height: 812 });
	const server = state();
	await mockApi(page, server);
	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.book-display', JSON.stringify({ size: 160, spacing: 12 }));
	});
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	await expect(continuing.getByRole('region')).toBeVisible();
	await expect(page.getByRole('button', { name: 'Cover Size', exact: true })).toHaveCount(0);
	await expect(continuing.locator('.book-cover-row')).toHaveAttribute('style', /--book-cover-size:\s*160px/);
	await expect(continuing.locator('.book-cover-row')).toHaveCSS('gap', '12px');
});

test('displays cover status without a status action in the dashboard scroller', async ({ page }) => {
	const server = state();
	await mockApi(page, server);
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	await expect(continuing.getByRole('img', { name: 'Reading Status: Reading', exact: true })).toBeVisible();
	await expect(continuing.getByRole('button', { name: /Reading status/ })).toHaveCount(0);
	await continuing.getByRole('link', { name: 'Open Book Details' }).focus();
	await page.keyboard.press('Tab');
	await expect(continuing.getByRole('button', { name: 'Read First Book' })).toBeFocused();
	await expect(page.getByRole('menu', { name: 'Reading Status' })).toHaveCount(0);
	await expect(page).toHaveURL('/');
});

test('refreshes status-based dashboard sections after book state changes', async ({ page }) => {
	const server = state();
	await mockApi(page, server);
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	const recent = page.locator('[data-dashboard-section="recently_added"]');
	const read = page.locator('[data-dashboard-section="read"]');
	await expect(continuing.getByTitle('First Book', { exact: true })).toBeVisible();
	await read.scrollIntoViewIfNeeded();
	await expect(read.getByText('No books in this section yet.')).toBeVisible();
	await expect(recent.getByText('No books in this section yet.')).toBeVisible();
	const count = (section: string) => server.feedRequests.filter((request) => request.section === section).length;
	const before = {
		continuing: count('continue_reading'),
		recent: count('recently_added'),
		read: count('read')
	};
	await page.evaluate(() => window.dispatchEvent(new CustomEvent('pandalibrary-book-state-changed', {
		detail: { bookId: 21 }
	})));
	await expect.poll(() => count('continue_reading')).toBe(before.continuing + 1);
	await expect.poll(() => count('read')).toBe(before.read + 1);
	expect(count('recently_added')).toBe(before.recent);
});

test('refreshes dashboard feeds immediately when books are added or made visible', async ({ page }) => {
	const server = state();
	await mockApi(page, server);
	await page.goto('/');
	const continuing = page.locator('[data-dashboard-section="continue_reading"]');
	const recent = page.locator('[data-dashboard-section="recently_added"]');
	const read = page.locator('[data-dashboard-section="read"]');
	await expect(continuing.getByTitle('First Book', { exact: true })).toBeVisible();
	await read.scrollIntoViewIfNeeded();
	await expect(read.getByText('No books in this section yet.')).toBeVisible();
	await expect(recent.getByText('No books in this section yet.')).toBeVisible();
	const count = (section: string) => server.feedRequests.filter((request) => request.section === section).length;
	const before = {
		continuing: count('continue_reading'),
		recent: count('recently_added'),
		read: count('read')
	};
	await page.evaluate(() => window.dispatchEvent(new Event('pandalibrary-bookheap-changed')));
	await expect.poll(() => count('continue_reading')).toBe(before.continuing + 1);
	await expect.poll(() => count('recently_added')).toBe(before.recent + 1);
	await expect.poll(() => count('read')).toBe(before.read + 1);
	const visibleBefore = count('recently_added');
	await page.evaluate(() => window.dispatchEvent(new Event('pandalibrary-books-changed')));
	await expect.poll(() => count('recently_added')).toBe(visibleBefore + 1);
});

test('localizes controls and fits a narrow viewport', async ({ page }) => {
	const server = state();
	server.locale = 'zh';
	await mockApi(page, server);
	await page.setViewportSize({ width: 360, height: 740 });
	await page.goto('/');
	await expect(page.getByRole('heading', { name: '概览', level: 1 })).toHaveClass('sr-only');
	await expect(page.locator('[data-dashboard-section]')).toHaveCount(4);
	expect(await page.evaluate(() => document.documentElement.scrollWidth))
		.toBeLessThanOrEqual(await page.evaluate(() => document.documentElement.clientWidth));
});
