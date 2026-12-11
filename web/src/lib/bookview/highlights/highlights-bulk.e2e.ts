import { expect, test, type Page } from '@playwright/test';

const stamp = '2026-02-01T00:00:00Z';

const file = {
	id: 31, format: 'pdf', size_bytes: 4096,
	download_url: `/api/v1/books/21/files/31?v=${'a'.repeat(64)}`,
	original_filename: 'annotations.pdf', created_at: stamp
};

const book = {
	id: 21, library_id: 1, owner_id: null, visibility: 'library', can_manage_visibility: false,
	title: 'Annotated Book', sort_title: 'Annotated Book', subtitle: null, description: 'A book with marks.',
	language: 'en', publisher: null, published_date: null, page_count: null, cover_url: null, cover_source: null,
	authors: [], series: null, tags: [], identifiers: [], genres: [], moods: [], age_rating: null,
	content_rating: null, ratings: [], field_sources: [], files: [file], created_at: stamp, updated_at: stamp
};

type Row = { id: string; text: string; body: string };

const rows: Row[] = [
	{ id: 'a', text: 'Alpha quote', body: '' },
	{ id: 'b', text: 'Beta quote', body: 'Beta comment' },
	{ id: 'c', text: 'Gamma quote', body: '' }
];

async function setup(page: Page) {
	const alive = new Set(rows.map((row) => row.id));
	const state = { alive, mutations: [] as { entity: string; id: string; op: string }[] };
	await page.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/auth/me') return route.fulfill({ json: {
			user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' }
		} });
		if (path === '/me/settings') return route.fulfill({ json: { settings: [] } });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path === '/sync/push') {
			const { mutations } = request.postDataJSON() as { mutations: { entity: string; id: string; op: string }[] };
			for (const mutation of mutations) {
				state.mutations.push(mutation);
				if (mutation.entity === 'highlights' && mutation.op === 'delete') state.alive.delete(mutation.id);
			}
			return route.fulfill({ json: { results: mutations.map((_, index) => ({ index, status: 'applied' })) } });
		}
		if (path === '/books/21') return route.fulfill({ json: { book } });
		if (path === '/books/21/shelves') return route.fulfill({ json: { shelves: [] } });
		if (path === '/books/21/reviews') return route.fulfill({ json: {
			mine: null, items: [], next_cursor: null, total: 0
		} });
		if (path === '/libraries/1') return route.fulfill({ json: {
			library: { id: 1, name: 'Fiction', slug: 'fiction', created_at: stamp, updated_at: stamp }
		} });
		if (path === '/me/books/21') {
			const highlights = rows.filter((row) => state.alive.has(row.id)).map((row) => ({
				id: row.id, book_id: 21, book_file_id: 31,
				locator: { type: 'pdf', page: 1 }, position: 0.5, text: row.text,
				body_md: row.body, asset_sha256: null, color: 'yellow', style: 'highlight',
				chapter: 'Chapter One', created_at: stamp, updated_at: stamp, deleted_at: null, rev: 1
			}));
			return route.fulfill({ json: { user_book: null, progress: null, highlights, bookmarks: [] } });
		}
		if (path === '/books') return route.fulfill({ json: { items: [], next_cursor: null } });
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	return state;
}

test('book annotations select all and delete every selected mark', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/books/21/highlights');
	const list = page.getByRole('region', { name: 'Highlights by chapter' });
	await expect(list.getByRole('listitem')).toHaveCount(3);
	await expect(list.getByRole('checkbox')).toHaveCount(3);

	await list.getByRole('checkbox').first().check();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Clear Selection' }).click();
	await expect(page.getByText('1 selected', { exact: true })).toHaveCount(0);

	await page.getByRole('checkbox', { name: 'Select All Annotations' }).check();
	await expect(page.getByText('3 selected', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Move Selected to Trash' }).click();
	const dialog = page.locator('#app-confirmation');
	await expect(dialog).toContainText('Move 3 selected annotations to Trash?');
	await dialog.locator('#app-confirmation-confirm').click();

	await expect.poll(() => state.mutations.length).toBe(3);
	expect(state.mutations.map((mutation) => `${mutation.op}:${mutation.id}`).sort())
		.toEqual(['delete:a', 'delete:b', 'delete:c']);
	await expect(list.getByRole('listitem')).toHaveCount(0);
	await expect(page.getByText('Moved 3 annotations to Trash.')).toBeVisible();
});
