import { expect, test, type Page } from '@playwright/test';

// The grid/list choice is one global store (`web/src/lib/catalog/view-mode.svelte.ts`) persisted
// as a bare string in localStorage under `pandalibrary.view`, defaulting to `grid`.

const stamp = '2026-11-03T00:00:00Z';

const library = {
	id: 1,
	name: 'Main',
	slug: 'main',
	visible_book_count: 12,
	created_at: stamp,
	updated_at: stamp
};

const shelf = {
	id: 7,
	kind: 'private',
	owner_id: 1,
	name: 'Weekend',
	description: null,
	created_by: 1,
	visible_book_count: 3,
	created_at: stamp,
	updated_at: stamp
};

const book = {
	id: 21,
	library_id: 1,
	title: 'A Book',
	sort_title: 'A Book',
	subtitle: null,
	description: null,
	language: null,
	publisher: null,
	published_date: null,
	page_count: null,
	cover_url: null,
	cover_source: null,
	authors: [{ id: 4, name: 'A Writer', role: 'author', position: 0 }],
	series: null,
	tags: [],
	identifiers: [],
	files: [],
	field_sources: [],
	created_at: stamp,
	updated_at: stamp
};

const searchResult = {
	id: 101,
	title: 'Dune',
	authors: ['Frank Herbert'],
	series: { id: 3, name: 'Dune', index: 1 },
	cover_url: null,
	rank: -1.25
};

async function authenticate(page: Page, role = 'user') {
	await page.route('**/api/v1/libraries?*', (route) => route.fulfill({ json: { items: [library], next_cursor: null } }));
	await page.route('**/api/v1/shelves?*', (route) => route.fulfill({ json: { items: [shelf], next_cursor: null } }));
	await page.route('**/api/v1/shelves', (route) => route.fulfill({ json: { items: [shelf], next_cursor: null } }));
	await page.route((url) => /^\/api\/v1\/(?:authors|series|tags)$/.test(url.pathname),
		(route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/books?*', (route) => route.fulfill({ json: { items: [book], next_cursor: null } }));
	await page.route('**/api/v1/books/count', (route) => route.fulfill({ json: { count: 1 } }));
	await page.route('**/api/v1/me/book-states?*', (route) => route.fulfill({ json: { items: [] } }));
	await page.route('**/api/v1/search?*', (route) => route.fulfill({ json: { items: [searchResult], next_cursor: null } }));
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], user_settings: []
	} }));
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) =>
		route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role, locale: 'en' } } })
	);
}

/** Overrides `authenticate`'s book-state route and records every batch the page asks for. */
async function countBookStateRequests(page: Page): Promise<string[]> {
	const requests: string[] = [];
	await page.route('**/api/v1/me/book-states?*', (route) => {
		requests.push(route.request().url());
		return route.fulfill({ json: { items: [] } });
	});
	return requests;
}

test('defaults search results to the catalog grid', async ({ page }) => {
	await authenticate(page);
	await page.goto('/search?q=dune');

	const results = page.locator('ol.book-grid');
	await expect(results).toBeVisible();
	await expect(results.locator('> li.relative.min-w-0[data-rank]')).toHaveCount(1);
	await expect(results.getByRole('link', { name: 'Open Book Details', exact: true })).toHaveAttribute('href', '/books/101');
	// Grid tiles carry no relevance text; only the list row shows the score.
	await expect(page.getByText('Relevance')).toHaveCount(0);
});

test('shares the view mode across the library, collection, and book indexes', async ({ page }) => {
	await authenticate(page);
	await page.goto('/libraries');
	const toggle = page.locator('button[data-view="grid"]');
	await expect(toggle).toBeVisible();

	await toggle.click();
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);

	await page.goto('/shelves');
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);

	await page.goto('/books');
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);
});

test('renders search results as rows in list mode', async ({ page }) => {
	await authenticate(page);
	await page.addInitScript(() => localStorage.setItem('pandalibrary.view', 'list'));
	await page.goto('/search?q=dune');

	const results = page.locator('ol.space-y-3');
	await expect(results).toBeVisible();
	// The row carries the series name as a second "Dune" link, so anchor on the title heading.
	await expect(results.getByRole('heading', { level: 3 }).getByRole('link', { name: 'Dune', exact: true }))
		.toHaveAttribute('href', '/books/101');
	await expect(page.getByRole('img', { name: 'Cover of Dune' })).toBeVisible();
	await expect(page.getByText('Relevance 1.25')).toBeVisible();
});

test('keeps the chosen mode after a reload', async ({ page }) => {
	await authenticate(page);
	await page.goto('/libraries');
	await page.locator('button[data-view="grid"]').click();
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);

	await page.reload();
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);
	await expect(page.locator('button[data-view="grid"]')).toHaveCount(0);
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.view'))).toBe('list');
});

test('migrates the legacy books view key without deleting it', async ({ page }) => {
	await authenticate(page);
	await page.addInitScript(() => localStorage.setItem('pandalibrary.books.view', 'list'));
	await page.goto('/books');

	await expect(page.locator('ul.space-y-3')).toHaveCount(1);
	await expect(page.locator('button[data-view="list"]')).toHaveCount(1);
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.view'))).toBe('list');
	expect(await page.evaluate(() => localStorage.getItem('pandalibrary.books.view'))).toBe('list');
});

test('asks for at most one book-state batch per grid results page', async ({ page }) => {
	await authenticate(page);
	const requests = await countBookStateRequests(page);
	await page.goto('/search?q=dune');

	await expect(page.locator('ol.book-grid > li.relative.min-w-0[data-rank]')).toHaveCount(1);
	await expect.poll(() => requests.length).toBeLessThanOrEqual(1);
	expect(requests.length).toBeLessThanOrEqual(1);
});

test('keeps index rows readable in list mode and covers in grid mode', async ({ page }) => {
	await authenticate(page);
	await page.addInitScript(() => localStorage.setItem('pandalibrary.view', 'list'));
	await page.goto('/libraries');

	const main = page.getByRole('main');
	const link = main.getByRole('link', { name: 'Main', exact: true });
	await expect(link).toHaveAttribute('href', '/libraries/1');
	await expect(main.locator('ul.space-y-3 > li').first()).toHaveClass(/flex items-center gap-4/);
	await expect(main.locator('ul.book-grid')).toHaveCount(0);

	await main.getByRole('button', { name: 'Switch to grid view', exact: true }).click();
	await expect(main.locator('ul.book-grid > li')).toHaveCount(1);
	await expect(main.getByRole('link', { name: 'Main', exact: true })).toHaveAttribute('href', '/libraries/1');
	await expect(main.locator('ul.book-grid > li').first().locator('a > div').first()).toHaveClass(/aspect-\[2\/3\]/);
});
