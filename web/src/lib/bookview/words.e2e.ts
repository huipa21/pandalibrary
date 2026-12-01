import { expect, test, type Page } from '@playwright/test';
import type { LookupWord } from '#lib/words/api.js';

const stamp = '2026-11-01T00:00:00Z';
const books = [1, 2].map((id) => ({
	id, library_id: 1, owner_id: null, visibility: 'library', can_manage_visibility: false,
	title: `Words Book ${id}`, sort_title: `Words Book ${id}`, subtitle: null, description: null,
	language: null, publisher: null, published_date: null, page_count: null, cover_url: null,
	cover_source: null, authors: [], series: null, tags: [], identifiers: [], field_sources: [],
	files: [], created_at: stamp, updated_at: stamp
}));
const words: LookupWord[] = [
	{
		id: 1, book_id: 1, text: 'apple', kind: 'word', lookup_count: 3, status: 'ok',
		source: {
			book_file_id: 21, locator: { type: 'pdf', page: 3 }, fraction: 0.4, chapter: 'Chapter 3'
		},
		entries: [
			{
				from: 'en', to: 'zh', source: 'mw', sourceName: 'Merriam-Webster',
				headword: 'apple', partOfSpeech: 'noun', definitions: ['a fruit'],
				match: 'exact', last_seen_at: stamp
			},
			{
				from: 'en', to: 'ja', source: 'jmdict', sourceName: 'JMdict',
				headword: 'apple', partOfSpeech: 'noun', definitions: ['ringo'],
				match: 'exact', last_seen_at: stamp
			}
		],
		wordbooks: [
			{ id: 10, name: 'Default', archived: false },
			{ id: 11, name: 'Old', archived: true }
		],
		first_looked_at: stamp, last_looked_at: stamp
	},
	{
		id: 2, book_id: 1, text: 'in time', kind: 'phrase', lookup_count: 1, status: 'no_result',
		source: { book_file_id: null, locator: {}, fraction: 0, chapter: '' },
		entries: [], wordbooks: [],
		first_looked_at: stamp, last_looked_at: stamp
	}
];

const tabBar = (page: Page) => page.getByRole('navigation', { name: 'Book sections' });

async function mockAPI(page: Page, options: { paginate?: boolean } = {}) {
	const bookRequests = new Map<number, number>();
	const wordsRequests: number[] = [];
	const wordQueries: string[] = [];
	const deleteRequests: number[] = [];
	const deleted = new Set<number>();
	let failure = false;
	await page.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' } } });
		if (path === '/sync/pull') return route.fulfill({ json: { cursor: 0, user_books: [], reading_progress: [], highlights: [], notes: [], user_settings: [] } });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/books') return route.fulfill({ json: { items: books, next_cursor: null } });
		if (path === '/libraries/1') return route.fulfill({ json: { library: { id: 1, name: 'Library' } } });
		if (/^\/me\/books\/\d+$/.test(path)) return route.fulfill({ json: { user_book: null, progress: null, highlights: [], bookmarks: [], notes: [] } });
		const removal = /^\/books\/(\d+)\/words\/(\d+)$/.exec(path);
		if (removal && request.method() === 'DELETE') {
			const id = Number(removal[2]);
			deleted.add(id);
			deleteRequests.push(id);
			return route.fulfill({ status: 204 });
		}
		const wordsMatch = /^\/books\/(\d+)\/words$/.exec(path);
		if (wordsMatch) {
			const id = Number(wordsMatch[1]);
			const q = (url.searchParams.get('q') ?? '').trim().toLowerCase();
			wordsRequests.push(id);
			wordQueries.push(q);
			if (failure) return route.fulfill({ status: 503, json: { title: 'Unavailable' } });
			const items = (id === 1 ? words : [])
				.filter((word) => !deleted.has(word.id))
				.filter((word) => !q || word.text.toLowerCase().includes(q) || (word.source.chapter ?? '').toLowerCase().includes(q));
			if (options.paginate && id === 1) {
				const cursor = url.searchParams.get('cursor');
				return route.fulfill({ json: cursor === null
					? { items: items.slice(0, 1), next_cursor: 'next', total: items.length, max_words: 1000 }
					: { items: items.slice(1), next_cursor: null, total: items.length, max_words: 1000 } });
			}
			return route.fulfill({ json: { items, next_cursor: null, total: items.length, max_words: 1000 } });
		}
		const book = /^\/books\/(\d+)$/.exec(path);
		if (book) {
			const id = Number(book[1]);
			bookRequests.set(id, (bookRequests.get(id) ?? 0) + 1);
			return route.fulfill({ json: { book: books[id - 1] } });
		}
		return route.fulfill({ json: { items: [], next_cursor: null, total: 0, mine: null } });
	});
	return {
		bookRequests,
		wordsRequests,
		wordQueries,
		deleteRequests,
		fail: (value: boolean) => { failure = value; }
	};
}

test('Words shows a searchable table and opens full details on demand', async ({ page }) => {
	const api = await mockAPI(page);
	await page.goto('/books/1/words');
	await expect(page).toHaveTitle('Words Book 1 · Words');
	await expect(tabBar(page).getByRole('link', { name: 'Words', exact: true })).toHaveAttribute('aria-current', 'page');
	await expect(page.getByRole('heading', { name: 'Words', exact: true })).toHaveCount(0);
	await expect(page.getByText('2 of 1000 words')).toBeVisible();
	await expect(page.getByText('a fruit')).toHaveCount(0);

	const table = page.locator('[data-book-words]');
	await expect(table.locator('tbody tr')).toHaveCount(2);

	const word = table.locator('[data-word-id="1"]');
	await expect(word.locator('[data-word-text]')).toHaveText('apple');
	await expect(word.locator('td').nth(2)).toHaveText('Word');
	await expect(word.locator('td').nth(4)).toHaveText('3');
	await expect(word.locator('td').nth(5)).toContainText('Default, Old');

	await word.getByRole('button', { name: 'View Details for apple', exact: true }).click();
	const details = page.locator('[data-word-details]');
	await expect(details).toBeVisible();
	await expect(details.getByRole('heading', { name: 'apple', exact: true })).toBeVisible();
	await expect(details).toContainText('Looked up 3 times');
	await expect(details).toContainText('a fruit');
	await expect(details).toContainText('ringo');
	await expect(details).toContainText('Merriam-Webster');
	await expect(details).toContainText('JMdict');
	await expect(details).toContainText('Chapter 3');
	await expect(details.getByRole('link', { name: 'Default', exact: true })).toHaveAttribute('href', '/wordbooks?id=10');
	await expect(details.getByRole('link', { name: 'Old', exact: true })).toHaveAttribute('href', '/wordbooks?id=11');
	await expect(details).toContainText('Archived');
	const context = details.getByRole('link', { name: 'Read in context' });
	const href = new URL((await context.getAttribute('href'))!, 'https://library.invalid');
	expect(href.pathname).toBe('/read/1/21');
	expect(JSON.parse(href.searchParams.get('locator')!)).toEqual({ type: 'pdf', page: 3 });
	expect(href.searchParams.get('fraction')).toBe('0.4');
	await details.getByRole('button', { name: 'Close', exact: true }).first().click();
	await expect(page.locator('[data-word-details]')).toHaveCount(0);

	const phrase = table.locator('[data-word-id="2"]');
	await expect(phrase.locator('[data-word-text]')).toHaveText('in time');
	await expect(phrase.locator('td').nth(2)).toHaveText('Phrase');
	await expect(phrase.locator('td').nth(3)).toContainText('No result');
	await phrase.getByRole('button', { name: 'View Details for in time', exact: true }).click();
	const phraseDetails = page.locator('[data-word-details]');
	await expect(phraseDetails).toContainText('Original source is unavailable');
	await phraseDetails.getByRole('button', { name: 'Close', exact: true }).first().click();

	await page.getByRole('searchbox', { name: 'Search Words', exact: true }).fill('in');
	await page.getByRole('button', { name: 'Search Words', exact: true }).click();
	await expect(table.locator('tbody tr')).toHaveCount(1);
	await expect(table.locator('tbody tr').first()).toContainText('in time');
	await expect(page.getByText('1 of 1000 words')).toBeVisible();
	expect(api.wordQueries).toEqual(['', 'in']);
});

test('Words selection deletes in bulk after confirmation', async ({ page }) => {
	const api = await mockAPI(page);
	await page.goto('/books/1/words');
	const table = page.locator('[data-book-words]');
	const deleteButton = page.getByRole('button', { name: 'Delete Selected Words', exact: true });
	await expect(deleteButton).toBeDisabled();

	await page.getByRole('checkbox', { name: 'Select apple', exact: true }).check();
	await page.getByRole('checkbox', { name: 'Select in time', exact: true }).check();
	await expect(page.getByText('2 selected')).toBeVisible();
	await expect(deleteButton).toBeEnabled();
	await deleteButton.click();

	const confirmation = page.locator('#app-confirmation');
	await expect(confirmation).toContainText('Delete 2 selected words');
	await confirmation.getByRole('button', { name: 'Confirm', exact: true }).click();

	await expect(table.locator('tbody tr')).toHaveCount(0);
	await expect(page.getByText('No words or phrases looked up in this book yet.')).toBeVisible();
	expect(api.deleteRequests.sort((a, b) => a - b)).toEqual([1, 2]);
});

test('Words loads the next page through the cursor', async ({ page }) => {
	const api = await mockAPI(page, { paginate: true });
	await page.goto('/books/1/words');
	const table = page.locator('[data-book-words]');
	await expect(table.locator('tbody tr')).toHaveCount(1);
	await page.getByRole('button', { name: 'Load more', exact: true }).click();
	await expect(table.locator('tbody tr')).toHaveCount(2);
	expect(api.wordsRequests).toEqual([1, 1]);
});

test('Words failure is distinct from an empty book and can be retried', async ({ page }) => {
	const api = await mockAPI(page);
	api.fail(true);
	await page.goto('/books/2/words');
	await expect(page.getByRole('alert')).toContainText('Could not load looked-up words.');
	await expect(page.getByText('No words or phrases looked up in this book yet.')).toHaveCount(0);
	api.fail(false);
	await page.getByRole('button', { name: 'Try again', exact: true }).click();
	await expect(page.getByText('No words or phrases looked up in this book yet.')).toBeVisible();
	expect(api.wordsRequests).toEqual([2, 2]);
});

test('Words tab and neighbor navigation replace history and preserve the book-list origin', async ({ page }) => {
	const api = await mockAPI(page);
	await page.goto('/books');
	await page.getByTitle('Words Book 1', { exact: true }).first().click({ position: { x: 10, y: 40 } });
	await expect(page).toHaveURL('/books/1');
	const historyLength = await page.evaluate(() => history.length);
	await tabBar(page).getByRole('link', { name: 'Words', exact: true }).click();
	await expect(page.locator('[data-book-words] tbody tr')).toHaveCount(2);
	await page.getByRole('button', { name: 'Next book', exact: true }).click();
	await expect(page).toHaveURL('/books/2/words');
	await expect(page.getByText('No words or phrases looked up in this book yet.')).toBeVisible();
	await expect(page.locator('[data-book-words]')).toHaveCount(0);
	expect(await page.evaluate(() => history.length)).toBe(historyLength);
	await tabBar(page).getByRole('link', { name: /^Back/ }).click();
	await expect(page).toHaveURL('/books');
	expect(api.wordsRequests).toEqual([1, 2]);
});
