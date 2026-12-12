import { expect, test, type Locator, type Page } from '@playwright/test';

const timestamp = '2026-11-03T00:00:00Z';
const book = {
	id: 21, library_id: 1, title: 'A Book', sort_title: 'A Book', subtitle: null,
	description: null, language: 'en', publisher: null, published_date: null,
	page_count: null, cover_url: null, cover_source: null, authors: [], series: null,
	tags: [], identifiers: [], field_sources: [],
	files: [{
		id: 31, format: 'pdf', original_filename: 'A Book.pdf', size_bytes: 4096,
		created_at: timestamp, download_url: '/api/v1/books/21/files/31?v=abc'
	}],
	created_at: timestamp, updated_at: timestamp
};
const shelf = {
	id: 7, name: 'My shelf', kind: 'private', owner_id: 1, description: null,
	created_by: 1, visible_book_count: 0, mode: 'manual', system_key: null,
	created_at: timestamp, updated_at: timestamp
};
const highlight = {
	id: 'highlight-1', book_id: 21, book_file_id: 31, locator: { type: 'pdf', page: 1 },
	position: 0.1, text: 'Example highlight', body_md: '', color: 'yellow', chapter: null,
	created_at: timestamp, updated_at: timestamp, deleted_at: null, rev: 1
};

async function mockApi(page: Page) {
	await page.route('**/api/v1/**', (route) => {
		const url = new URL(route.request().url());
		const path = url.pathname.slice('/api/v1'.length);
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: { user: {
			id: 1, username: 'admin', display_name: 'Admin', role: 'admin', locale: 'en'
		} } });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [],
			bookmarks: [], user_settings: []
		} });
		if (path === '/messages/unread-count') return route.fulfill({ json: { unread: 0 } });
		if (path === '/shelves/7') return route.fulfill({ json: { shelf } });
		if (path.startsWith('/shelves/system/')) return route.fulfill({ json: {
			shelf: { ...shelf, id: 8, mode: 'system', system_key: path.split('/').at(-1) }
		} });
		if (path === '/books/21') return route.fulfill({ json: { book } });
		if (path === '/libraries/1') return route.fulfill({ json: {
			library: { id: 1, name: 'Library', slug: 'library', created_at: timestamp, updated_at: timestamp }
		} });
		if (path === '/me/books/21') return route.fulfill({ json: {
			user_book: null, progress: null, bookmarks: [], highlights: [highlight]
		} });
		if (path === '/books/21/reviews') return route.fulfill({ json: {
			mine: null, items: [], next_cursor: null, total: 0
		} });
		if (path === '/books') return route.fulfill({ json: { items: [book], next_cursor: null } });
		if ([
			'/authors', '/series', '/tags', '/libraries', '/shelves', '/shelves/7/books',
			'/me/book-states', '/me/activities', '/me/notes', '/search'
		].includes(path)) return route.fulfill({ json: { items: [], next_cursor: null, total: 0 } });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		return route.fulfill({ status: 404, json: { title: 'Unknown fixture endpoint', status: 404 } });
	});
}

async function fieldStyle(field: Locator) {
	await expect(field).toBeVisible();
	return field.evaluate((element) => {
		const style = getComputedStyle(element);
		return {
			height: element.getBoundingClientRect().height,
			fontSize: style.fontSize,
			fontWeight: style.fontWeight,
			lineHeight: style.lineHeight,
			paddingTop: style.paddingTop,
			paddingRight: style.paddingRight,
			paddingBottom: style.paddingBottom,
			paddingLeft: style.paddingLeft,
			borderWidth: style.borderTopWidth,
			borderRadius: style.borderTopLeftRadius,
			borderColor: style.borderTopColor,
			backgroundColor: style.backgroundColor,
			color: style.color
		};
	});
}

async function checkNarrowLayout(page: Page, field: Locator) {
	await page.setViewportSize({ width: 320, height: 844 });
	await expect(field).toBeVisible();
	const box = await field.boundingBox();
	if (!box) throw new Error('Filter field is not visible');
	expect.soft(box.x).toBeGreaterThanOrEqual(0);
	expect.soft(box.x + box.width).toBeLessThanOrEqual(320);
	expect.soft(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(320);
	await page.setViewportSize({ width: 1280, height: 900 });
}

for (const theme of ['light', 'dark']) {
	test(`search controls share the header style in ${theme} mode`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await mockApi(page);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/books');
		const standard = await fieldStyle(page.getByRole('banner').getByRole('searchbox'));
		for (const destination of [
			{ path: '/notes', label: 'Search Annotations' },
			{ path: '/books/21/highlights', label: 'Search Annotations' }
		]) {
			await page.goto(destination.path);
			const field = page.getByRole('main').getByRole('searchbox');
			await expect(field).toHaveAccessibleName(destination.label);
			expect(await fieldStyle(field), destination.path).toEqual(standard);
			await checkNarrowLayout(page, field);
		}
	});

	test(`page filters match All Books in ${theme} mode`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await mockApi(page);
		await page.setViewportSize({ width: 1280, height: 900 });
		await page.goto('/books');

		await page.getByRole('button', { name: /^Filters/ }).click();
		const author = page.locator('#filter-author');
		const standard = await fieldStyle(author);
		const standardSearch = await fieldStyle(page.getByRole('banner').getByRole('searchbox'));
		expect(standard).toMatchObject({
			height: 36, fontSize: '14px', fontWeight: '400', lineHeight: 'normal',
			paddingTop: '0px', paddingRight: '12px', paddingBottom: '0px', paddingLeft: '12px',
			borderWidth: '1px', borderRadius: '6px'
		});
		expect(standardSearch, 'filters and search boxes share one control token').toEqual(standard);
		for (const name of ['Switch to list view', 'Filters']) {
			expect((await page.getByRole('main').getByRole('button', { name }).boundingBox())?.height, name).toBe(36);
		}
		expect((await author.boundingBox())?.width, 'facet selects fill the filter panel').toBeGreaterThanOrEqual(200);
		await checkNarrowLayout(page, author);

		await page.goto('/notes');
		const notes = page.locator('#notes-query');
		expect.soft(await fieldStyle(notes), 'Annotation search').toEqual(standardSearch);
		await checkNarrowLayout(page, notes);

		await page.goto('/shelves/7');
		const collectionSort = page.getByRole('button', { name: 'Sort', exact: true });
		expect.soft((await fieldStyle(collectionSort)).height, 'Collection sort').toBe(36);
		await checkNarrowLayout(page, collectionSort);

		await page.goto('/books/21/files');
		await expect(page.getByRole('combobox', { name: 'Sort Files', exact: true })).toHaveCount(0);

		await page.goto('/books/21/highlights');
		const highlightsSearch = page.getByRole('searchbox', { name: 'Search Annotations' });
		const highlightsSort = page.getByRole('combobox', { name: 'Sort Annotations', exact: true });
		expect.soft(await fieldStyle(highlightsSearch), 'Highlights search').toEqual(standardSearch);
		expect.soft(await fieldStyle(highlightsSort), 'Highlights sort').toEqual(standard);
		await checkNarrowLayout(page, highlightsSearch);
		await highlightsSort.selectOption('newest');
		await expect(page).toHaveURL(/sort=newest/);
	});
}

test('library reading status is a multi-select URL filter while collections and All Books omit it', async ({ page }) => {
	await mockApi(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/library/1');

	const main = page.getByRole('main');
	const filtersButton = main.getByRole('button', { name: /^Filters/ });
	const help = main.getByText('Filters your own reading data only; collection membership is not changed.');
	await expect(help).toHaveCount(0);
	await filtersButton.click();
	await expect(help).toBeVisible();

	await main.getByRole('checkbox', { name: 'Unread', exact: true }).check();
	await expect.poll(() => new URL(page.url()).searchParams.get('reading_status')).toBe('unread');
	await main.getByRole('checkbox', { name: 'Reading', exact: true }).check();
	await expect.poll(() => new URL(page.url()).searchParams.get('reading_status')).toBe('unread,reading');
	await expect(main.getByRole('button', { name: 'Remove Status: Unread' })).toBeVisible();
	await expect(main.getByRole('button', { name: 'Remove Status: Reading' })).toBeVisible();

	await main.getByRole('button', { name: 'Remove Status: Unread' }).click();
	await expect.poll(() => new URL(page.url()).searchParams.get('reading_status')).toBe('reading');
	await expect(main.getByRole('button', { name: 'Remove Status: Unread' })).toHaveCount(0);

	await main.getByRole('button', { name: 'Clear all filters' }).click();
	await expect.poll(() => new URL(page.url()).searchParams.has('reading_status')).toBe(false);
	await expect(main.getByRole('button', { name: 'Clear all filters' })).toHaveCount(0);

	await page.goto('/shelves/7');
	await expect(page.getByRole('main').getByText('Reading Status (Personal)')).toHaveCount(0);

	await page.goto('/books');
	await expect(page.getByRole('main').getByText('Reading Status (Personal)')).toHaveCount(0);
});
