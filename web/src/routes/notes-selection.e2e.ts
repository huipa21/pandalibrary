import { expect, test, type Page } from '@playwright/test';

type Row = {
	id: string;
	book_id: number;
	book_title: string;
	kind: 'highlight' | 'comment' | 'review';
	content: string;
	created_at: string;
	book_file_id?: number;
	highlight_id?: string;
	anchor?: string;
};

const stamp = '2026-02-01T00:00:00Z';

const rows: Row[] = [
	{
		id: 'h1', book_id: 1, book_title: 'First Book', kind: 'highlight',
		content: 'First highlight', created_at: '2026-02-03T00:00:00Z', book_file_id: 11, highlight_id: 'h1'
	},
	{
		id: 'h2', book_id: 2, book_title: 'Second Book', kind: 'comment',
		content: 'Second comment', created_at: '2026-02-02T00:00:00Z', book_file_id: 12, highlight_id: 'h2',
		anchor: 'Quoted text'
	},
	{
		id: '9', book_id: 3, book_title: 'Third Book', kind: 'review',
		content: 'A review', created_at: '2026-02-01T00:00:00Z'
	}
];

/** The multi-page part rows a group delete has to take with their comment. */
const groupRows = new Map<number, { id: string; group: string }[]>([
	[1, [{ id: 'h1', group: 'g1' }]],
	[2, [{ id: 'h2', group: 'g2' }, { id: 'h2b', group: 'g2' }]]
]);

async function setup(page: Page) {
	const alive = new Set([
		...rows.map((row) => row.id),
		...[...groupRows.values()].flat().map((row) => row.id)
	]);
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
		if (path === '/me/notes') {
			const items = rows.filter((row) => state.alive.has(row.id))
				.map((row) => ({ ...row, cover_url: null, updated_at: stamp }));
			return route.fulfill({ json: {
				items, next_cursor: null, total: items.length,
				counts: { highlight: 1, comment: 1, review: 1 }
			} });
		}
		if (path === '/search/annotations') {
			const query = (url.searchParams.get('q') ?? '').toLowerCase();
			const kind = url.searchParams.get('kind') ?? '';
			const items = rows.filter((row) => state.alive.has(row.id)
				&& row.content.toLowerCase().includes(query)
				&& (kind === '' || row.kind === kind))
				.map((row) => ({ ...row, cover_url: null, updated_at: stamp, position: 0.5 }));
			return route.fulfill({ json: { items } });
		}
		const book = /^\/me\/books\/(\d+)$/.exec(path);
		if (book) {
			const bookId = Number(book[1]);
			const highlights = (groupRows.get(bookId) ?? [])
				.filter((row) => state.alive.has(row.id))
				.map((row) => ({
					id: row.id, book_id: bookId, book_file_id: 10 + bookId,
					locator: { type: 'pdf', page: 1, group: row.group }, position: 0.5, text: row.id,
					body_md: '', asset_sha256: null, color: 'yellow', style: 'highlight', chapter: null,
					created_at: stamp, updated_at: stamp, deleted_at: null, rev: 1
				}));
			return route.fulfill({ json: { user_book: null, progress: null, highlights, bookmarks: [] } });
		}
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	return state;
}

test('dashboard annotations select, select all and delete one comment with its group', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/notes');
	const feed = page.getByRole('list', { name: 'Your annotations, newest first' });
	await expect(feed.getByRole('listitem')).toHaveCount(3);
	await expect(feed.getByRole('checkbox')).toHaveCount(2);

	const selectAll = page.getByRole('checkbox', { name: 'Select All Annotations' });
	await selectAll.check();
	await expect(page.getByText('2 selected', { exact: true })).toBeVisible();
	await selectAll.uncheck();
	await expect(page.getByText('2 selected', { exact: true })).toHaveCount(0);

	await feed.getByRole('checkbox', { name: /Second Book/ }).check();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
	await page.getByRole('button', { name: 'Move Selected to Trash' }).click();
	const dialog = page.locator('#app-confirmation');
	await expect(dialog).toContainText('Move 1 selected annotations to Trash?');
	await dialog.locator('#app-confirmation-confirm').click();

	await expect.poll(() => state.mutations.length).toBe(2);
	expect(state.mutations.map((mutation) => `${mutation.op}:${mutation.id}`).sort())
		.toEqual(['delete:h2', 'delete:h2b']);
	await expect(feed.getByRole('listitem')).toHaveCount(2);
	await expect(page.getByText('Moved 1 annotations to Trash.')).toBeVisible();
});

test('dashboard annotation search rows can be selected', async ({ page }) => {
	await setup(page);
	await page.goto('/notes?q=highlight');
	const matches = page.getByRole('list', { name: 'Matching annotations, newest first' });
	await expect(matches.getByRole('listitem')).toHaveCount(1);
	await expect(matches.getByRole('checkbox')).toHaveCount(1);
	await page.getByRole('checkbox', { name: 'Select All Annotations' }).check();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
});
