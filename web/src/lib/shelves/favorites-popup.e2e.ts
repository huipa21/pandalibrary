import { expect, test, type Page } from '@playwright/test';

const book = {
	id: 21, library_id: 1, title: 'A Book', sort_title: 'A Book', subtitle: null, description: null,
	language: null, publisher: null, published_date: null, page_count: null, cover_url: null, cover_source: null,
	authors: [{ id: 4, name: 'A Writer', role: 'author', position: 0 }], series: null, tags: [],
	identifiers: [], files: [], field_sources: [],
	created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
};

const bookAt = (id: number) => ({ ...book, id, title: `Book ${id}`, sort_title: `Book ${id}` });

const systemShelf = (id: number, key: string, count: number) => ({
	id, kind: 'private', mode: 'system', system_key: key, owner_id: 1, name: key,
	description: null, created_by: 1, visible_book_count: count,
	created_at: '2026-11-03T00:00:00Z', updated_at: '2026-11-03T00:00:00Z'
});

const BOOKS_ROUTE = '**/api/v1/shelves/system/favorites/books?*';

async function authenticate(page: Page, favoritesCount = 1) {
	await page.route('**/api/v1/setup', (route) => route.fulfill({ json: { required: false } }));
	await page.route('**/api/v1/auth/me', (route) => route.fulfill({ json: {
		user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' }
	} }));
	await page.route('**/api/v1/me/profile**', (route) => route.fulfill({ json: {
		user: { id: 1, username: 'reader', display_name: 'Reader', email: '', role: 'user', locale: 'en' }
	} }));
	await page.route('**/api/v1/me/settings*', (route) => route.fulfill({ json: { settings: [] } }));
	await page.route('**/api/v1/me/book-states**', (route) => route.fulfill({ json: { items: [] } }));
	await page.route('**/api/v1/sync/pull?*', (route) => route.fulfill({ json: {
		cursor: 0, user_books: [], reading_progress: [], highlights: [], user_settings: []
	} }));
	await page.route('**/api/v1/shelves**', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/libraries**', (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.route('**/api/v1/shelves/system/unshelved', (route) =>
		route.fulfill({ json: { shelf: systemShelf(8, 'unshelved', 0) } }));
	await page.route('**/api/v1/shelves/system/favorites', (route) =>
		route.fulfill({ json: { shelf: systemShelf(9, 'favorites', favoritesCount) } }));
	await page.route(BOOKS_ROUTE, (route) =>
		route.fulfill({ json: { items: [book], next_cursor: null } }));
	await page.route('**/api/v1/books/21', (route) => route.fulfill({ json: { book } }));
}

async function openDialog(page: Page) {
	await page.goto('/books');
	await page.getByTestId('favorites-nav-button').click();
	return page.getByRole('dialog', { name: 'Favorites' });
}

test('Favorites popup opens from the header, lists books, and closes with X or Escape', async ({ page }) => {
	await authenticate(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	await page.goto('/books');

	const trigger = page.getByTestId('favorites-nav-button');
	await expect(trigger).toHaveAttribute('aria-haspopup', 'dialog');
	await expect(page.getByTestId('favorites-nav-count')).toHaveText('1');

	await trigger.click();
	const dialog = page.getByRole('dialog', { name: 'Favorites' });
	await expect(dialog).toBeVisible();
	await expect(dialog.getByTestId('favorites-dialog-link')).toHaveCount(1);
	await expect(dialog.getByTestId('favorites-dialog-link')).toContainText('A Book');

	await dialog.getByRole('button', { name: 'Close' }).click();
	await expect(dialog).toBeHidden();
	await expect(trigger).toBeFocused();

	await trigger.click();
	await expect(dialog).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(dialog).toBeHidden();
	await expect(trigger).toBeFocused();
});

test('Favorites popup opens a book without leaving the popup behind', async ({ page }) => {
	await authenticate(page);
	await page.setViewportSize({ width: 1280, height: 900 });
	const dialog = await openDialog(page);

	await dialog.getByTestId('favorites-dialog-link').click();
	await expect(page).toHaveURL('/books/21');
	await expect(dialog).toBeHidden();
	await expect(page.locator('#main-content')).toBeFocused();
});

test('Favorites popup loads the next page when the list scrolls to the end', async ({ page }) => {
	await authenticate(page);
	await page.unroute(BOOKS_ROUTE);
	const firstPage = Array.from({ length: 24 }, (_, index) => bookAt(index + 1));
	const cursors: (string | null)[] = [];
	await page.route(BOOKS_ROUTE, (route) => {
		const cursor = new URL(route.request().url()).searchParams.get('cursor');
		cursors.push(cursor);
		return route.fulfill({
			json: cursor === 'next'
				? { items: [bookAt(25)], next_cursor: null }
				: { items: firstPage, next_cursor: 'next' }
		});
	});
	await page.setViewportSize({ width: 1280, height: 900 });
	const dialog = await openDialog(page);

	const list = dialog.getByTestId('favorites-dialog-list');
	await expect(list.getByTestId('favorites-dialog-link')).toHaveCount(24);
	await list.evaluate((element) => {
		element.scrollTop = element.scrollHeight;
		element.dispatchEvent(new Event('scroll'));
	});

	await expect(dialog.getByTestId('favorites-dialog-link')).toHaveCount(25);
	await expect(dialog.getByTestId('favorites-dialog-link').filter({ hasText: 'Book 25' })).toBeVisible();
	expect(cursors).toContain('next');
});

test('Favorites popup keeps loaded books and retries a failed next page', async ({ page }) => {
	await authenticate(page);
	await page.unroute(BOOKS_ROUTE);
	const firstPage = Array.from({ length: 24 }, (_, index) => bookAt(index + 1));
	let moreAttempts = 0;
	await page.route(BOOKS_ROUTE, (route) => {
		const cursor = new URL(route.request().url()).searchParams.get('cursor');
		if (cursor === 'next') {
			moreAttempts += 1;
			if (moreAttempts === 1) {
				return route.fulfill({ status: 500, contentType: 'application/problem+json', json: { status: 500 } });
			}
			return route.fulfill({ json: { items: [bookAt(25)], next_cursor: null } });
		}
		return route.fulfill({ json: { items: firstPage, next_cursor: 'next' } });
	});
	await page.setViewportSize({ width: 1280, height: 900 });
	const dialog = await openDialog(page);

	const list = dialog.getByTestId('favorites-dialog-list');
	await expect(list.getByTestId('favorites-dialog-link')).toHaveCount(24);
	await list.evaluate((element) => {
		element.scrollTop = element.scrollHeight;
		element.dispatchEvent(new Event('scroll'));
	});

	await expect(dialog.getByRole('button', { name: 'Try again' })).toBeVisible();
	await expect(list.getByTestId('favorites-dialog-link')).toHaveCount(24);
	await dialog.getByRole('button', { name: 'Try again' }).click();
	await expect(list.getByTestId('favorites-dialog-link')).toHaveCount(25);
	await expect(list.getByTestId('favorites-dialog-link').filter({ hasText: 'Book 25' })).toBeVisible();
});

test('Favorites popup shows the empty state', async ({ page }) => {
	await authenticate(page, 0);
	await page.unroute(BOOKS_ROUTE);
	await page.route(BOOKS_ROUTE, (route) => route.fulfill({ json: { items: [], next_cursor: null } }));
	await page.setViewportSize({ width: 390, height: 844 });
	const dialog = await openDialog(page);

	await expect(dialog.getByText('This collection has no books you can see.')).toBeVisible();
	await expect(dialog.getByTestId('favorites-dialog-link')).toHaveCount(0);
});

test('Favorites popup retries the first page after an error', async ({ page }) => {
	await authenticate(page);
	await page.unroute(BOOKS_ROUTE);
	let attempts = 0;
	await page.route(BOOKS_ROUTE, (route) => {
		attempts += 1;
		if (attempts === 1) {
			return route.fulfill({ status: 500, contentType: 'application/problem+json', json: { status: 500 } });
		}
		return route.fulfill({ json: { items: [book], next_cursor: null } });
	});
	await page.setViewportSize({ width: 1280, height: 900 });
	const dialog = await openDialog(page);

	await expect(dialog.getByRole('button', { name: 'Try again' })).toBeVisible();
	await dialog.getByRole('button', { name: 'Try again' }).click();
	await expect(dialog.getByTestId('favorites-dialog-link')).toHaveCount(1);
	await expect(dialog.getByTestId('favorites-dialog-link')).toContainText('A Book');
});
