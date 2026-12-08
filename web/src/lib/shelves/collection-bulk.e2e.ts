import { expect, test, type Page } from '@playwright/test';

test.use({ serviceWorkers: 'block' });

declare global {
	interface Window { __bulkEvents?: string[] }
}

const timestamp = '2026-11-03T00:00:00Z';

type RecordedRequest = {
	method: string;
	pathname: string;
	search: string;
};

type BulkRequestBody = {
	book_ids?: number[];
	from_shelf_id?: number;
};

type RecordedBulkBody = {
	path: string;
	body: BulkRequestBody;
};

const shelf = (id: number, name: string, visibleBookCount = 2) => ({
	id,
	kind: 'private' as const,
	owner_id: 1,
	name,
	description: null,
	created_by: 1,
	visible_book_count: visibleBookCount,
	created_at: timestamp,
	updated_at: timestamp,
	mode: 'manual' as const,
	system_key: null
});

const book = (id: number, title: string) => ({
	id,
	library_id: 1,
	title,
	sort_title: title,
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
	created_at: timestamp,
	updated_at: timestamp
});

type MockBook = ReturnType<typeof book>;
type CollectionPageOptions = {
	automaticRules?: boolean;
	shelfBooks?: (removedIDs: readonly number[]) => readonly MockBook[];
};

function recordedBulkEvents(page: Page) {
	return page.evaluate(() => window.__bulkEvents ?? []);
}

async function mockCollectionPage(page: Page, options: CollectionPageOptions = {}) {
	const requests: RecordedRequest[] = [];
	const bulkBodies: RecordedBulkBody[] = [];
	const shelfBookQueries: string[] = [];
	const removedShelfBookIDs = new Set<number>();
	const ruleGroup = {
		id: 'rule-1',
		name: 'Rule matches',
		rules: { match: 'all' as const, conditions: [{ field: 'title', op: 'contains', value: 'Rule' }] }
	};
	const shelves = [
		options.automaticRules
			? { ...shelf(7, 'Weekend reads'), mode: 'automatic' as const, rule_groups: [ruleGroup] }
			: shelf(7, 'Weekend reads'),
		shelf(9, 'Later reads')
	];
	const books = [book(21, 'A Book'), book(22, 'B Book')];

	await page.addInitScript(() => {
		localStorage.setItem('pandalibrary.view', 'grid');
		const events: string[] = [];
		window.__bulkEvents = events;
		for (const name of [
			'pandalibrary-books-changed',
			'pandalibrary-libraries-changed',
			'pandalibrary-shelves-changed'
		]) {
			window.addEventListener(name, () => events.push(name));
		}
	});
	await page.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const pathname = url.pathname;
		const path = pathname.slice('/api/v1'.length);
		const method = request.method();
		requests.push({ method, pathname, search: url.search });

		if (path === '/display') {
			return route.fulfill({ json: {
				version: 1,
				time_zone: 'auto',
				date_format: { kind: 'preset', id: 'medium' },
				time_format: { kind: 'preset', id: 'short' }
			} });
		}
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') {
			return route.fulfill({ json: { user: {
				id: 1,
				username: 'reader',
				display_name: 'Reader',
				role: 'admin',
				locale: 'en'
			} } });
		}
		if (path === '/sync/pull') {
			return route.fulfill({ json: {
				cursor: 0,
				user_books: [],
				reading_progress: [],
				highlights: [],
				bookmarks: [],
				user_settings: []
			} });
		}
		if (path === '/sync/push') return route.fulfill({ json: { results: [] } });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/me/book-states') return route.fulfill({ json: { items: [] } });
		if (path === '/version') {
			return route.fulfill({ json: {
				version: 'test',
				commit: 'test',
				commit_date: timestamp,
				dirty: false,
				release: null
			} });
		}
		if (path === '/wordbooks') return route.fulfill({ json: { wordbooks: [] } });
		if (path === '/libraries') {
			return route.fulfill({ json: { items: [{
				id: 1,
				name: 'Fiction',
				slug: 'fiction',
				visible_book_count: books.length,
				created_at: timestamp,
				updated_at: timestamp
			}], next_cursor: null } });
		}
		if (path === '/books/count') return route.fulfill({ json: { count: books.length } });
		if (path === '/me/notes' || path === '/admin/bookheap/items') {
			return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		}
		if (path.startsWith('/shelves/system/')) {
			if (path.endsWith('/books')) return route.fulfill({ json: { items: [], next_cursor: null } });
			const key = path.endsWith('favorites') ? 'favorites' : 'unshelved';
			return route.fulfill({ json: { shelf: {
				key,
				name: key === 'favorites' ? 'Favorites' : 'Unshelved',
				mode: 'automatic',
				shelf_id: null,
				visible_book_count: 0
			} } });
		}
		if (path === '/shelves' && method === 'GET') {
			return route.fulfill({ json: { items: shelves, next_cursor: null } });
		}
		if (path === '/shelves/7' && method === 'GET') {
			return route.fulfill({ json: { shelf: shelves[0] } });
		}
		if (path === '/shelves/9' && method === 'GET') {
			return route.fulfill({ json: { shelf: shelves[1] } });
		}
		if (path === '/shelves/7/books' && method === 'GET') {
			shelfBookQueries.push(url.search);
			const items = options.shelfBooks?.([...removedShelfBookIDs]) ?? books;
			return route.fulfill({ json: { items, next_cursor: null } });
		}
		if (path === '/shelves/7/books/remove' && method === 'POST') {
			const body = request.postDataJSON() as BulkRequestBody;
			bulkBodies.push({ path, body });
			const ids = body.book_ids ?? [];
			for (const id of ids) removedShelfBookIDs.add(id);
			return route.fulfill({ json: { succeeded: ids, failed: [] } });
		}
		if (path === '/shelves/9/books/move' && method === 'POST') {
			const body = request.postDataJSON() as BulkRequestBody;
			bulkBodies.push({ path, body });
			const ids = body.book_ids ?? [];
			for (const id of ids) removedShelfBookIDs.add(id);
			return route.fulfill({ json: { succeeded: ids, failed: [] } });
		}
		if (['/authors', '/series', '/tags'].includes(path)) {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		if (path === '/books' && method === 'GET') {
			return route.fulfill({ json: { items: books, next_cursor: null } });
		}
		if (path.startsWith('/dashboard/sections/') && path.endsWith('/books')) {
			return route.fulfill({ json: { items: [], next_cursor: null } });
		}
		return route.fulfill({
			status: 404,
			contentType: 'application/problem+json',
			body: JSON.stringify({ status: 404, title: 'Not found' })
		});
	});

	return { requests, bulkBodies, shelfBookQueries };
}

test('checker appears and selecting does not shift the book grid', async ({ page }) => {
	await mockCollectionPage(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/shelves/7');

	const main = page.getByRole('main');
	const checker = main.locator('button[aria-pressed]');
	const grid = main.locator('ul.book-grid');
	const toolbar = main.locator('div.flex.flex-wrap.items-end.gap-3');
	await expect(grid.getByTitle('A Book', { exact: true })).toBeVisible();
	await expect(checker).toBeVisible();
	await expect(checker).toHaveAttribute('aria-label', 'Select multiple books');
	await expect(checker).toHaveAttribute('aria-pressed', 'false');

	const gridBefore = await grid.boundingBox();
	const toolbarBefore = await toolbar.boundingBox();
	if (!gridBefore || !toolbarBefore) throw new Error('Book grid or toolbar is missing');

	await checker.click();
	await main.getByRole('checkbox', { name: 'Select A Book', exact: true }).check();
	const bar = page.getByTestId('selection-bulk-bar');
	await expect(bar).toBeVisible();
	await expect(page.getByTestId('selection-count')).toHaveText('1 selected');
	await expect(page.getByTestId('selection-toolbar-overlay')).toBeVisible();
	await expect(page.getByTestId('selection-remove')).toHaveText('Remove');

	const gridAfter = await grid.boundingBox();
	const toolbarAfter = await toolbar.boundingBox();
	if (!gridAfter || !toolbarAfter) throw new Error('Book grid or toolbar disappeared in selection mode');
	expect(Math.abs(gridAfter.y - gridBefore.y)).toBeLessThanOrEqual(1);
	expect(Math.abs(toolbarAfter.height - toolbarBefore.height)).toBeLessThanOrEqual(1);

	await expect(toolbar).toBeHidden();
	expect(await toolbar.evaluate((node) => node.hasAttribute('inert'))).toBe(true);
	await expect(page.locator('#sort-books')).toBeHidden();

	await page.getByTestId('selection-exit').click();
	await expect(bar).toHaveCount(0);
	await expect(page.getByTestId('selection-toolbar-overlay')).toHaveCount(0);
	await expect(toolbar).toBeVisible();
	expect(await toolbar.evaluate((node) => node.hasAttribute('inert'))).toBe(false);
	await expect(checker).toBeVisible();
	await expect(checker).toHaveAttribute('aria-label', 'Select multiple books');
	await expect(checker).toBeFocused();
	const gridExited = await grid.boundingBox();
	if (!gridExited) throw new Error('Book grid disappeared after Exit');
	expect(Math.abs(gridExited.y - gridBefore.y)).toBeLessThanOrEqual(1);
});

test('Remove only clears collection membership', async ({ page }) => {
	const server = await mockCollectionPage(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/shelves/7');

	const main = page.getByRole('main');
	await expect(main.getByTitle('A Book', { exact: true })).toBeVisible();
	const listLoads = server.shelfBookQueries.length;
	await main.locator('button[aria-pressed]').click();
	await main.getByRole('checkbox', { name: 'Select A Book', exact: true }).check();
	await expect(page.getByTestId('selection-delete')).toHaveCount(0);
	await page.getByTestId('selection-remove').click();

	const dialog = page.locator('dialog#collection-bulk-remove');
	await expect(dialog).toBeVisible();
	await expect(dialog).toContainText(/automatic rules stay in the collection/i);
	await dialog.getByRole('button', { name: 'Remove', exact: true }).click();

	await expect(page.getByTestId('toast').filter({ hasText: 'manual membership' })).toBeVisible();
	const events = await recordedBulkEvents(page);
	expect(events).toContain('pandalibrary-shelves-changed');
	expect(events).not.toContain('pandalibrary-books-changed');
	expect(events).not.toContain('pandalibrary-libraries-changed');
	expect(server.requests.filter((request) => request.method === 'POST')).toEqual([{
		method: 'POST',
		pathname: '/api/v1/shelves/7/books/remove',
		search: ''
	}]);
	expect(server.bulkBodies).toEqual([{
		path: '/shelves/7/books/remove',
		body: { book_ids: [21] }
	}]);
	expect(server.requests.some((request) =>
		request.method === 'DELETE' && request.pathname === '/api/v1/books/21'
	)).toBe(false);
	expect(server.requests.some((request) =>
		request.method === 'PUT' && (request.pathname === '/api/v1/shelves/9' || request.pathname.startsWith('/api/v1/shelves/9/'))
	)).toBe(false);
	expect(server.requests.some((request) =>
		request.pathname === '/api/v1/shelves/9' || request.pathname.startsWith('/api/v1/shelves/9/')
	)).toBe(false);
	await expect.poll(() => server.shelfBookQueries.length).toBe(listLoads + 1);
	await expect(page.getByTestId('selection-bulk-bar')).toHaveCount(0);
	await expect(main.locator('button[aria-pressed]')).toBeFocused();
});

test('Move adds to target collection then removes from current', async ({ page }) => {
	const server = await mockCollectionPage(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/shelves/7');

	const main = page.getByRole('main');
	await expect(main.getByTitle('A Book', { exact: true })).toBeVisible();
	const listLoads = server.shelfBookQueries.length;
	await main.locator('button[aria-pressed]').click();
	await main.getByRole('checkbox', { name: 'Select A Book', exact: true }).check();
	await page.getByTestId('selection-move').click();

	const dialog = page.locator('dialog#collection-bulk-move');
	await expect(dialog).toBeVisible();
	const destination = dialog.locator('#collection-bulk-move-destination');
	await expect(destination).toBeEnabled();
	expect(await destination.locator('option').evaluateAll((options) =>
		options.map((option) => (option as HTMLOptionElement).value)
	)).toEqual(['', '9']);
	await destination.selectOption('9');
	await dialog.getByRole('button', { name: 'Move to Collection', exact: true }).click();

	await expect(page.getByTestId('toast').filter({ hasText: 'Moved 1 book(s) to the collection.' })).toBeVisible();
	const events = await recordedBulkEvents(page);
	expect(events).toContain('pandalibrary-shelves-changed');
	expect(events).not.toContain('pandalibrary-books-changed');
	expect(events).not.toContain('pandalibrary-libraries-changed');
	expect(server.requests.filter((request) => request.method === 'POST')).toEqual([{
		method: 'POST',
		pathname: '/api/v1/shelves/9/books/move',
		search: ''
	}]);
	expect(server.bulkBodies).toEqual([{
		path: '/shelves/9/books/move',
		body: { book_ids: [21], from_shelf_id: 7 }
	}]);
	expect(server.requests.some((request) =>
		request.method === 'DELETE' && request.pathname === '/api/v1/books/21'
	)).toBe(false);
	await expect.poll(() => server.shelfBookQueries.length).toBe(listLoads + 1);
	await expect(page.getByTestId('selection-bulk-bar')).toHaveCount(0);
	await expect(main.locator('button[aria-pressed]')).toBeFocused();
});

test('Remove keeps books still matched by automatic rules', async ({ page }) => {
	const manualBook = book(21, 'A Book');
	const ruleBook = book(22, 'Rule Book');
	const server = await mockCollectionPage(page, {
		automaticRules: true,
		shelfBooks: (removedIDs) => removedIDs.includes(21) ? [ruleBook] : [manualBook, ruleBook]
	});
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/shelves/7');

	const main = page.getByRole('main');
	const grid = main.locator('ul.book-grid');
	await expect(grid.getByTitle('A Book', { exact: true })).toBeVisible();
	await expect(grid.getByTitle('Rule Book', { exact: true })).toBeVisible();
	const listLoads = server.shelfBookQueries.length;
	await main.locator('button[aria-pressed]').click();
	await main.getByRole('checkbox', { name: 'Select A Book', exact: true }).check();
	await page.getByTestId('selection-remove').click();

	const dialog = page.locator('dialog#collection-bulk-remove');
	await expect(dialog).toBeVisible();
	await dialog.getByRole('button', { name: 'Remove', exact: true }).click();

	await expect(page.getByTestId('toast')
		.filter({ hasText: /manual membership/i })
		.filter({ hasText: /automatic rules remain/i })).toBeVisible();
	expect(server.requests.filter((request) => request.method === 'POST')).toEqual([{
		method: 'POST',
		pathname: '/api/v1/shelves/7/books/remove',
		search: ''
	}]);
	expect(server.bulkBodies).toEqual([{
		path: '/shelves/7/books/remove',
		body: { book_ids: [21] }
	}]);
	await expect.poll(() => server.shelfBookQueries.length).toBe(listLoads + 1);
	await expect(grid.getByTitle('Rule Book', { exact: true })).toBeVisible();
	await expect(grid.getByTitle('A Book', { exact: true })).toHaveCount(0);
});
