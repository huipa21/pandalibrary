import { expect, test, type Page } from '@playwright/test';
import { confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import type { TrashItem, TrashLibraryDecision, TrashReference } from './api.js';

// Mirrors the value exported by `./api.ts`. Imported as a literal because Playwright's
// transform cannot follow the `#lib` alias for runtime imports inside that module.
const libraryChoiceRequiredCode = 'library_choice_required';

const key = ({ type, id }: TrashReference) => JSON.stringify([type, id]);

/** 1×1 PNG served for the book and wordbook cover endpoints of the trashed rows. */
const coverPng = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFAAH/q842iQAAAABJRU5ErkJggg==';

// Server-shaped rows: books and formats carry a subtitle plus their library as
// restore target, trashed books have no reachable cover endpoint, and every
// entry, annotation and review row has an empty subtitle and restore target.
// Only a note carrying a comment has a markdown `body`; highlights never do.
const initial: TrashItem[] = [
	{
		id: '1', type: 'book', title: 'Deleted book', subtitle: 'An author', restoreTo: 'Main library',
		deletedAt: '2026-11-15T10:30:00Z', cover: { kind: 'book', id: 1, title: 'Deleted book' }
	},
	{
		id: '2', type: 'format', title: 'deleted-book.pdf', subtitle: 'PDF', restoreTo: 'Main library',
		deletedAt: '2026-11-14T08:05:00Z',
		cover: { kind: 'book', id: 2, title: 'Formatted book', url: '/api/v1/books/2/cover' }
	},
	{
		id: '1', type: 'wordbook', title: 'Deleted wordbook', deletedAt: '2026-11-13T00:00:00Z',
		cover: { kind: 'wordbook', id: 1, title: 'Deleted wordbook', color: 'navy' }
	},
	{
		id: 'entry:7', type: 'word', title: 'Deleted word', deletedAt: '2026-11-12T00:00:00Z',
		cover: { kind: 'wordbook', id: 2, title: 'Vocabulary', url: '/api/v1/wordbooks/2/cover' }
	},
	{
		id: 'highlight:3', type: 'highlight', title: 'Deleted highlight', deletedAt: '2026-10-02T12:00:00Z',
		cover: { kind: 'book', id: 3, title: 'Highlighted book' }
	},
	{
		id: 'note:1', type: 'note', title: 'Deleted annotation', body: 'A **useful** comment',
		deletedAt: '2026-10-01T09:00:00Z',
		cover: { kind: 'book', id: 3, title: 'Highlighted book' }
	},
	{
		id: 'review:42', type: 'review', title: 'Old review', deletedAt: '2026-10-01T00:00:00Z',
		cover: { kind: 'book', id: 4, title: 'Reviewed book' }
	}
];

async function setup(page: Page, options: { timeZone?: string; role?: string } = {}) {
	const state = {
		items: [...initial], failAction: false, libraryChoiceRequired: false, errorStatus: 503, errorDetail: 'Unavailable',
		actions: [] as { method: string; items: TrashReference[]; library?: TrashLibraryDecision }[]
	};
	await page.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/me/settings') return route.fulfill({ json: { settings: options.timeZone ? [{
			key: 'display.preferences.v1', value: {
				version: 1, time_zone: options.timeZone,
				date_format: { kind: 'preset', id: 'iso' },
				time_format: { kind: 'preset', id: '24h_seconds' }
			}, updated_at: 0, rev: 1
		}] : [] } });
		if (path === '/auth/me') return route.fulfill({ json: {
			user: { id: 1, username: 'reader', display_name: 'Reader', role: options.role ?? 'admin', locale: 'en' }
		} });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (/^\/(books|wordbooks)\/\d+\/cover$/.test(path)) return route.fulfill({
			status: 200, contentType: 'image/png', body: Buffer.from(coverPng, 'base64')
		});
		if (path === '/admin/libraries') return route.fulfill({ json: {
			items: [{ id: 7, name: 'Reading Room' }], next_cursor: null
		} });
		if (path.startsWith('/trash')) {
			if (request.method() !== 'GET') {
				const { items, library } = request.postDataJSON() as { items: TrashReference[]; library?: TrashLibraryDecision };
				state.actions.push({ method: request.method(), items, ...(library ? { library } : {}) });
				if (state.libraryChoiceRequired) {
					// Stale listing: the book's library is already in Trash, so the server asks for the choice.
					state.libraryChoiceRequired = false;
					return route.fulfill({ status: 409, contentType: 'application/problem+json', json: {
						detail: 'The library of the selected books is in the trash: restore the library or move the books.',
						code: libraryChoiceRequiredCode, items
					} });
				}
				if (state.failAction) return route.fulfill({
					status: state.errorStatus, contentType: 'application/problem+json', json: { detail: state.errorDetail }
				});
				const keys = new Set(items.map(key));
				state.items = state.items.filter((item) => !keys.has(key(item)));
				return route.fulfill({ status: 204 });
			}
			const filters = url.searchParams.getAll('filter');
			const search = (url.searchParams.get('search') ?? '').toLowerCase();
			return route.fulfill({ json: { items: state.items.filter((item) =>
				(filters.length === 0 || filters.includes(item.type)) && item.title.toLowerCase().includes(search)
			) } });
		}
		if (path === '/wordbooks') return route.fulfill({ json: { wordbooks: [] } });
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	return state;
}

async function openFilters(page: Page) {
	const trigger = page.locator('.trash-filter-trigger');
	await trigger.click();
	const panel = page.getByRole('dialog', { name: 'Filter', exact: true });
	await expect(panel).toBeVisible();
	return { trigger, panel };
}

test('the legacy trash route redirects to Others and keeps filters', async ({ page }) => {
	await setup(page);
	await page.goto('/trash?filter=library');
	await expect(page).toHaveURL('/others/trash?filter=library');
	await expect(page.getByRole('heading', { level: 1, name: 'Trash', exact: true })).toHaveClass(/sr-only/);
});

test('Trash toolbar orders select, search and filter controls and filters by repeated detail types', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	await expect(page.getByTestId('trash-row')).toHaveCount(7);
	await expect(page.getByRole('heading', { level: 1, name: 'Trash', exact: true })).toHaveCount(1);
	await expect(page.getByRole('heading', { level: 1, name: 'Trash', exact: true })).toHaveClass(/sr-only/);
	await expect(page.getByRole('searchbox', { name: 'Search Trash' })).toHaveClass(/\bcontrol-field\b/);
	const selectAll = page.getByRole('checkbox', { name: 'Select all results', exact: true });
	const filter = page.locator('.trash-filter-trigger');
	const [selectBox, searchBox, filterBox] = await Promise.all(
		[selectAll, page.getByRole('searchbox', { name: 'Search Trash' }), filter].map(async (control) => {
			const box = await control.boundingBox();
			if (!box) throw new Error('trash toolbar control has no layout box');
			return box;
		})
	);
	expect(selectBox.x + selectBox.width).toBeLessThanOrEqual(searchBox.x);
	expect(searchBox.x + searchBox.width).toBeLessThanOrEqual(filterBox.x);

	const { trigger, panel } = await openFilters(page);
	await expect(trigger).toHaveAttribute('aria-expanded', 'true');
	const books = panel.getByRole('checkbox', { name: 'Books', exact: true });
	const format = panel.getByRole('checkbox', { name: 'Format', exact: true });
	const notes = panel.getByRole('checkbox', { name: 'Notes', exact: true });
	await expect(books).not.toBeChecked();
	await expect(books).not.toHaveJSProperty('indeterminate', true);
	await books.check();
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
	await expect(format).toBeChecked();
	await format.uncheck();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	await expect(books).toHaveJSProperty('indeterminate', true);
	await expect(trigger).toHaveAccessibleName('Filter, 1 selected');
	await notes.check();
	await expect(page.getByTestId('trash-row')).toHaveCount(3);
	await expect(trigger).toHaveAccessibleName('Filter, 3 selected');
	await panel.getByRole('checkbox', { name: 'Book', exact: true }).uncheck();
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
	await expect(books).not.toBeChecked();
	await expect(books).toHaveJSProperty('indeterminate', false);
	await format.check();
	await expect(page.getByTestId('trash-row')).toHaveCount(3);
	await expect(books).toHaveJSProperty('indeterminate', true);
	await expect(trigger).toHaveAccessibleName('Filter, 3 selected');

	await page.keyboard.press('Escape');
	await expect(panel).toBeHidden();
	await expect(trigger).toBeFocused();
	await trigger.click();
	await expect(page.getByRole('dialog', { name: 'Filter', exact: true })).toBeVisible();
	await page.locator('.trash-summary').click();
	await expect(page.getByRole('dialog', { name: 'Filter', exact: true })).toBeHidden();

	await openFilters(page);
	await page.getByRole('dialog', { name: 'Filter', exact: true }).getByRole('button', { name: 'All Types', exact: true }).click();
	await expect(page.getByTestId('trash-row')).toHaveCount(7);
	await expect(trigger).toHaveAccessibleName('Filter');
});

test('Trash reports no results for a detail type without deleted items', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const { panel } = await openFilters(page);
	await panel.getByRole('checkbox', { name: 'Passage', exact: true }).check();
	await expect(page.getByTestId('trash-row')).toHaveCount(0);
	await expect(page.getByText('No deleted items match your search or filter.', { exact: true })).toBeVisible();
	await panel.getByRole('checkbox', { name: 'Wordbook', exact: true }).check();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	await expect(page.getByTestId('trash-row')).toContainText('Deleted wordbook');
});

test('Trash keeps search alongside the active detail filters', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const { panel } = await openFilters(page);
	await panel.getByRole('checkbox', { name: 'Notes', exact: true }).check();
	await page.keyboard.press('Escape');
	const search = page.getByRole('searchbox', { name: 'Search Trash' });
	await search.fill('annotation');
	await page.getByRole('search', { name: 'Search Trash', exact: true }).getByRole('searchbox').press('Enter');
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	await expect(page.getByTestId('trash-row')).toContainText('Deleted annotation');
	await page.getByRole('button', { name: 'Clear search', exact: true }).click();
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
});

test('Trash restores mixed selections from the header and permanently deletes a typed group', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/others/trash');
	await expect(page.getByTestId('trash-row').getByRole('button')).toHaveCount(0);
	await page.getByRole('checkbox', { name: 'Select Deleted book', exact: true }).check();
	await page.getByRole('checkbox', { name: 'Select Deleted annotation', exact: true }).check();
	await confirmInApp(page, () =>
		page.getByRole('button', { name: 'Restore selected', exact: true }).click()
	);
	await expect(page.getByTestId('trash-row')).toHaveCount(5);
	expect(state.actions[0]).toEqual({ method: 'POST', items: [
		{ id: '1', type: 'book' }, { id: 'note:1', type: 'note' }
	] });
	await page.getByRole('checkbox', { name: 'Select Deleted word', exact: true }).check();
	await page.getByRole('checkbox', { name: 'Select deleted-book.pdf', exact: true }).check();
	const deleteSelected = page.getByRole('button', { name: 'Delete selected permanently', exact: true });
	await confirmInApp(page, () => deleteSelected.click(), true, (message: string) => {
		expect(message).toContain('2 item(s)');
	});
	await expect(page.getByTestId('trash-row')).toHaveCount(3);
	expect(state.actions[1]).toEqual({ method: 'DELETE', items: [
		{ id: '2', type: 'format' }, { id: 'entry:7', type: 'word' }
	] });
});

test('Trash reveals row checkboxes on hover, keyboard focus and while a selection exists, and keeps retry after failures', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/others/trash');
	const header = page.locator('.trash-toolbar');
	const boxes = page.getByTestId('trash-row').getByRole('checkbox');
	await expect(boxes).toHaveCount(7);
	const wordbookRow = page.getByTestId('trash-row').filter({ hasText: 'Deleted wordbook' });
	const wordbook = page.getByRole('checkbox', { name: 'Select Deleted wordbook', exact: true });
	await expect(wordbook).toHaveCSS('opacity', '0');
	await expect(header.getByRole('button', { name: 'Restore selected', exact: true })).toBeDisabled();
	await wordbookRow.hover();
	await expect(wordbook).toHaveCSS('opacity', '1');
	await page.getByTestId('trash-row').filter({ hasText: 'Old review' }).hover();
	await expect(wordbook).toHaveCSS('opacity', '0');
	await wordbook.focus();
	await expect(wordbook).toHaveCSS('opacity', '1');
	await wordbook.check();
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Old review' }).getByRole('checkbox')).toHaveCSS('opacity', '1');
	await expect(header.getByRole('button', { name: 'Restore selected', exact: true }).locator('[data-icon="undo"]')).toBeVisible();
	await expect(header.getByRole('button', { name: 'Delete selected permanently', exact: true }).locator('[data-icon="trash"]')).toBeVisible();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
	await header.getByRole('button', { name: 'Clear selection', exact: true }).click();
	await expect(header.getByRole('button', { name: 'Restore selected', exact: true })).toBeDisabled();
	await expect(boxes).toHaveCount(7);
	await expect(wordbook).not.toBeChecked();

	state.failAction = true;
	await wordbook.check();
	await confirmInApp(page, () => header.getByRole('button', { name: 'Delete selected permanently', exact: true }).click());
	await expect(page.getByRole('alert')).toContainText('The action failed');
	state.failAction = false;
	await confirmInApp(page, () => page.getByRole('alert').getByRole('button', { name: 'Try again' }).click());
	await expect(page.getByTestId('trash-row')).toHaveCount(6);
});

test('Trash select-all checkbox covers every row and group actions require a selection', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const selectAll = page.getByRole('checkbox', { name: 'Select all results', exact: true });
	const restoreSelected = page.getByRole('button', { name: 'Restore selected', exact: true });
	const deleteSelected = page.getByRole('button', { name: 'Delete selected permanently', exact: true });
	await expect(selectAll).toBeVisible();
	await expect(selectAll).toBeEnabled();
	await expect(selectAll).not.toBeChecked();
	await expect(selectAll).toHaveJSProperty('indeterminate', false);
	// The header actions stay mounted so the search field keeps its width; they idle as disabled.
	await expect(restoreSelected).toBeVisible();
	await expect(restoreSelected).toBeDisabled();
	await expect(deleteSelected).toBeDisabled();
	await page.getByRole('checkbox', { name: 'Select Deleted wordbook', exact: true }).check();
	await expect(restoreSelected).toBeEnabled();
	await expect(deleteSelected).toBeEnabled();
	await expect(selectAll).toHaveJSProperty('indeterminate', true);
	await selectAll.check();
	await expect(selectAll).toBeChecked();
	await expect(selectAll).toHaveJSProperty('indeterminate', false);
	await expect(page.getByText('7 selected', { exact: true })).toBeVisible();
	for (const box of await page.getByTestId('trash-row').getByRole('checkbox').all()) await expect(box).toBeChecked();
	await selectAll.uncheck();
	await expect(page.getByText('7 selected', { exact: true })).toHaveCount(0);
	await expect(restoreSelected).toBeDisabled();
	await expect(deleteSelected).toBeDisabled();
	await page.getByTestId('trash-row').first().hover();
	await expect(page.getByRole('checkbox', { name: 'Select Deleted book', exact: true })).toHaveCSS('opacity', '1');
});

// The backend emits an empty restore target for entries, so the owning wordbook cover names the destination.
test('Trash restore confirmation names the destination wordbook of an entry', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	await page.getByRole('checkbox', { name: 'Select Deleted word', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click(), true, (message: string) => {
		expect(message).toContain('Deleted word');
		expect(message).toContain('Vocabulary');
	});
	await expect(page.getByTestId('trash-row')).toHaveCount(6);
});

test('Trash success receipts are app-level toasts that survive filter changes until dismissed', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	await page.getByRole('checkbox', { name: 'Select Deleted word', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click());
	const receipt = page.getByTestId('toast').getByText('Restored 1 item(s).', { exact: true });
	await expect(receipt).toBeVisible();
	const { panel } = await openFilters(page);
	await panel.getByRole('checkbox', { name: 'Notes', exact: true }).check();
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
	// The receipt lives in the app-level toast region, so a filter change no longer clears it.
	await expect(receipt).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(panel).toBeHidden();
	await page.getByTestId('toast-close').click();
	await expect(page.getByTestId('toast')).toHaveCount(0);
});

test('Trash groups months with the display time zone used by row dates', async ({ page }) => {
	const state = await setup(page, { timeZone: 'Pacific/Kiritimati' });
	state.items = [{ id: 'note:9', type: 'note', title: 'Late October note', deletedAt: '2026-10-31T12:00:00Z' }];
	await page.goto('/others/trash');
	// A note without a comment body still shows its title and renders no markdown body.
	await expect(page.getByTestId('trash-row').locator('.item-name')).toHaveText('Late October note');
	await expect(page.getByTestId('trash-row').locator('.note-body')).toHaveCount(0);
	await expect(page.getByTestId('trash-row').locator('.item-date')).toHaveText('2026-11-01');
	await expect(page.locator('.trash-month h2')).toHaveText('November 2026');
});

test('Trash rows show the deletion date, time, cover, detail tag and subtitle without row actions', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const book = page.getByTestId('trash-row').filter({ hasText: 'Deleted book' });
	await expect(book.locator('.item-meta .item-date')).toHaveText(/2026/);
	await expect(book.locator('.item-meta .item-time')).toHaveText(/\d{1,2}:\d{2}/);
	await expect(book.locator('.item-date')).not.toHaveText(await book.locator('.item-time').innerText());
	await expect(book.locator('.type-badge')).toHaveText('Book');
	await expect(book.locator('.subtitle')).toHaveText('An author');
	await expect(book.locator('.restore-to')).toHaveText('From Main library');
	const bookCover = book.locator('.cover-link');
	await expect(bookCover).toHaveCount(1);
	// A div, not a span: the cover root is a div, so a span wrapper would nest block content in phrasing content.
	await expect(bookCover).toHaveJSProperty('tagName', 'DIV');
	await expect(bookCover).toHaveAttribute('aria-hidden', 'true');
	await expect(bookCover.locator('.generated-cover')).toHaveCount(1);
	await expect(book.getByRole('button')).toHaveCount(0);
	await expect(book.getByRole('img')).toHaveCount(0);
	const wordbook = page.getByTestId('trash-row').filter({ hasText: 'Deleted wordbook' });
	await expect(wordbook.locator('.cover-link .generated-cover')).toHaveCount(1);
	await expect(wordbook.locator('.cover-link').getByRole('img')).toHaveCount(0);
	// navy spine #142044 proves the wordbook palette color reaches the generated cloth cover.
	await expect(wordbook.locator('.cover-link .cover-spine')).toHaveCSS('background-color', 'rgb(20, 32, 68)');
	await expect(page.locator('.trash-row .color-swatch')).toHaveCount(0);
	const format = page.getByTestId('trash-row').filter({ hasText: 'deleted-book.pdf' });
	await expect(format.locator('.subtitle')).toHaveText('PDF');
	await expect(format.locator('.cover-link img')).toHaveCount(1);
	await expect(format.locator('.cover-link img')).toHaveAttribute('src', /\/api\/v1\/books\/2\/cover/);
	await expect(format.locator('.type-badge')).toHaveText('Format');
	const entry = page.getByTestId('trash-row').filter({ has: page.getByText('Deleted word', { exact: true }) });
	await expect(entry.locator('.cover-link img')).toHaveCount(1);
	await expect(entry.locator('.cover-link img')).toHaveAttribute('src', /\/api\/v1\/wordbooks\/2\/cover/);
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Deleted highlight' }).locator('.type-badge')).toHaveText('Highlight');
	// The note's comment body renders as sanitized markdown under the selected text, and a highlight has none.
	const note = page.getByTestId('trash-row').filter({ has: page.getByText('Deleted annotation', { exact: true }) });
	await expect(note.locator('.note-body')).toHaveText('A useful comment');
	await expect(note.locator('.note-body strong')).toHaveText('useful');
	await expect(note.locator('.subtitle')).toHaveCount(0);
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Deleted highlight' }).locator('.note-body')).toHaveCount(0);
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Old review' }).locator('.type-badge')).toHaveText('Review');
});

test('Trash keeps entry, annotation and review rows free of subtitle and restore target', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	for (const title of ['Deleted word', 'Deleted highlight', 'Deleted annotation', 'Old review']) {
		const row = page.getByTestId('trash-row').filter({ has: page.getByText(title, { exact: true }) });
		await expect(row.locator('.subtitle')).toHaveCount(0);
		await expect(row.locator('.restore-to')).toHaveCount(0);
	}
	await expect(page.locator('.trash-row .note-body')).toHaveCount(1);
	await expect(page.locator('.trash-row .color-swatch')).toHaveCount(0);
});

// Synthetic row: the backend emits an empty restore target for entries, but the UI still hides a target repeating the subtitle.
test('Trash hides a restore target that repeats the subtitle on a synthetic row', async ({ page }) => {
	const state = await setup(page);
	state.items = [{ id: 'note:5', type: 'note', title: 'Repeated target', subtitle: 'A book', restoreTo: 'A book', deletedAt: '2026-10-01T00:00:00Z' }];
	await page.goto('/others/trash');
	const row = page.getByTestId('trash-row');
	await expect(row.locator('.item-name')).toHaveText('Repeated target');
	// The note carries no comment body, so the markdown body element stays out of the row.
	await expect(row.locator('.note-body')).toHaveCount(0);
	await expect(row.locator('.subtitle')).toHaveText(['A book']);
	await expect(row.locator('.restore-to')).toHaveCount(0);
});

test('Trash rows keep the deletion time stacked under the date in one metadata cell', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const row = page.getByTestId('trash-row').filter({ hasText: 'Deleted book' });
	const meta = row.locator('.item-meta');
	const badge = row.locator('.type-badge');
	const title = row.locator('.item-title');
	const select = row.locator('.trash-select');
	const cover = row.locator('.cover-link');
	await expect(meta).toHaveCount(1);
	await expect(meta.locator('time')).toHaveCount(2);
	await expect(meta.locator('time').first()).toHaveClass(/\bitem-date\b/);
	await expect(meta.locator('time').last()).toHaveClass(/\bitem-time\b/);
	await expect(meta).toHaveCSS('flex-direction', 'column');
	await expect(select).toHaveCount(1);
	await expect(select).toHaveCSS('opacity', '0');

	async function boxes() {
		const [rowBox, selectBox, metaBox, dateBox, timeBox, coverBox, badgeBox, titleBox] = await Promise.all(
			[row, select, meta, meta.locator('.item-date'), meta.locator('.item-time'), cover, badge, title].map(async (locator) => {
				const box = await locator.boundingBox();
				if (!box) throw new Error('trash row part has no layout box');
				return box;
			})
		);
		return { rowBox, selectBox, metaBox, dateBox, timeBox, coverBox, badgeBox, titleBox };
	}

	const wide = await boxes();
	expect(wide.timeBox.y).toBeGreaterThanOrEqual(wide.dateBox.y + wide.dateBox.height - 1);
	expect(Math.abs(wide.timeBox.x - wide.dateBox.x)).toBeLessThan(1);
	expect(wide.selectBox.width).toBeGreaterThanOrEqual(15);
	expect(wide.selectBox.x + wide.selectBox.width).toBeLessThanOrEqual(wide.metaBox.x);
	expect(wide.coverBox.x).toBeGreaterThanOrEqual(wide.metaBox.x + wide.metaBox.width);
	expect(wide.coverBox.width).toBeGreaterThan(30);
	expect(wide.coverBox.x + wide.coverBox.width).toBeLessThanOrEqual(wide.titleBox.x);
	expect(wide.titleBox.x).toBeGreaterThanOrEqual(wide.metaBox.x + wide.metaBox.width);
	expect(wide.badgeBox.y).toBeLessThan(wide.rowBox.y + wide.rowBox.height / 2);
	expect(wide.badgeBox.x + wide.badgeBox.width).toBeLessThanOrEqual(wide.rowBox.x + wide.rowBox.width);

	await page.setViewportSize({ width: 400, height: 800 });
	const narrow = await boxes();
	expect(narrow.timeBox.y).toBeGreaterThanOrEqual(narrow.dateBox.y + narrow.dateBox.height - 1);
	expect(Math.abs(narrow.timeBox.x - narrow.dateBox.x)).toBeLessThan(1);
	expect(narrow.selectBox.x + narrow.selectBox.width).toBeLessThanOrEqual(narrow.metaBox.x);
	expect(narrow.coverBox.x).toBeGreaterThanOrEqual(narrow.metaBox.x + narrow.metaBox.width);
	expect(narrow.coverBox.width).toBeGreaterThan(30);
	expect(narrow.coverBox.x + narrow.coverBox.width).toBeLessThanOrEqual(narrow.rowBox.x + narrow.rowBox.width);
	expect(narrow.titleBox.y).toBeGreaterThanOrEqual(narrow.metaBox.y + narrow.metaBox.height - 1);
	expect(narrow.titleBox.x + narrow.titleBox.width).toBeLessThanOrEqual(narrow.rowBox.x + narrow.rowBox.width);
	expect(narrow.badgeBox.y).toBeLessThan(narrow.rowBox.y + narrow.rowBox.height / 2);
	expect(narrow.badgeBox.x).toBeGreaterThan(narrow.metaBox.x + narrow.metaBox.width);
});

test('Trash overview counts every top-level group', async ({ page }) => {
	await setup(page);
	await page.goto('/others/trash');
	const summary = page.locator('.trash-summary');
	await expect(summary.getByRole('heading', { level: 2, name: 'Trash Overview', exact: true })).toBeVisible();
	await expect(summary.getByText('7 deleted item(s)', { exact: true })).toBeVisible();
	for (const [label, count] of [['Books', '2'], ['Wordbooks', '2'], ['Highlights', '1'], ['Notes', '2']] as const) {
		const row = summary.locator('dt').filter({ hasText: new RegExp(`^${label}$`) }).locator('..');
		await expect(row.locator('dd')).toHaveText(count);
	}
	await expect(summary.getByRole('heading', { level: 3 })).toHaveCount(0);
});

test('Trash hides the admin-only Libraries group from readers', async ({ page }) => {
	await setup(page, { role: 'user' });
	await page.goto('/others/trash');
	const summary = page.locator('.trash-summary');
	await expect(summary.getByText('7 deleted item(s)', { exact: true })).toBeVisible();
	// The server keeps the library branch behind admin, so a reader gets no summary row that can never fill.
	await expect(summary.locator('dt').filter({ hasText: /^Libraries$/ })).toHaveCount(0);
	await expect(summary.locator('dt')).toHaveCount(4);
	const { panel } = await openFilters(page);
	await expect(panel.getByRole('checkbox', { name: 'Books', exact: true })).toBeVisible();
	await expect(panel.getByRole('checkbox', { name: 'Libraries', exact: true })).toHaveCount(0);
});

test('Trash explains review restore conflicts without losing the selected review', async ({ page }) => {
	const state = await setup(page);
	state.items = [{ id: 'review:42', type: 'review', title: 'Old review', deletedAt: '2026-10-01T00:00:00Z' }];
	state.failAction = true;
	state.errorStatus = 409;
	state.errorDetail = 'a review already exists for this book and user';
	await page.goto('/others/trash');
	const checkbox = page.getByRole('checkbox', { name: 'Select Old review', exact: true });
	await checkbox.check();
	await confirmInApp(page, () =>
		page.getByRole('button', { name: 'Restore selected', exact: true }).click()
	);
	await expect(page.getByRole('alert')).toContainText('A newer review already exists for this book.');
	await expect(page.getByRole('alert')).toContainText('permanently delete the old review from Trash');
	await expect(checkbox).toBeChecked();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	expect(state.actions[0]).toEqual({ method: 'POST', items: [{ id: 'review:42', type: 'review' }] });
	state.errorDetail = 'parent highlight is deleted';
	await confirmInApp(page, () =>
		page.getByRole('alert').getByRole('button', { name: 'Try again' }).click()
	);
	await expect(page.getByRole('alert')).toContainText('The action failed');
	await expect(page.getByRole('alert')).not.toContainText('A newer review');
	await expect(checkbox).toBeChecked();
});

// Server-shaped library row: the name is the title, the slug the subtitle, and a
// trashed library has no restore target because restoring it is the reverse move.
const closedLibrary: TrashItem = {
	id: '3', type: 'library', title: 'Closed library', subtitle: 'closed-library',
	deletedAt: '2026-11-10T09:00:00Z'
};

// Server-shaped book whose library is in Trash, so restoring it needs the decision.
const orphanedBook: TrashItem = {
	id: '9', type: 'book', title: 'Orphaned book', subtitle: 'An author', restoreTo: 'Closed library',
	deletedAt: '2026-11-16T10:00:00Z', libraryId: 3, libraryTrashed: true,
	cover: { kind: 'book', id: 9, title: 'Orphaned book' }
};

test('Trash lists a trashed library in the Libraries group and restores it by reference', async ({ page }) => {
	const state = await setup(page);
	state.items = [closedLibrary];
	await page.goto('/others/trash');
	const summary = page.locator('.trash-summary');
	const libraries = summary.locator('dt').filter({ hasText: /^Libraries$/ }).locator('..');
	await expect(libraries.locator('dd')).toHaveText('1');
	const { panel } = await openFilters(page);
	const group = panel.getByRole('checkbox', { name: 'Libraries', exact: true });
	await expect(group).not.toBeChecked();
	await group.check();
	const row = page.getByTestId('trash-row');
	await expect(row).toHaveCount(1);
	await expect(row.locator('.item-name')).toHaveText('Closed library');
	await expect(row.locator('.subtitle')).toHaveText('closed-library');
	await expect(row.locator('.type-badge')).toHaveText('Library');
	await expect(row.getByRole('checkbox', { name: 'Select Closed library', exact: true })).toBeVisible();
	await panel.getByRole('button', { name: 'All Types', exact: true }).click();
	await page.keyboard.press('Escape');
	await page.getByRole('checkbox', { name: 'Select Closed library', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click(), true, (message: string) => {
		expect(message).toBe('Restore “Closed library” from Trash?');
	});
	await expect(page.getByTestId('trash-row')).toHaveCount(0);
	await expect(page.getByText('Restored 1 item(s).', { exact: true })).toBeVisible();
	await expect(page.getByText('Trash is empty.', { exact: true })).toBeVisible();
	expect(state.actions[0]).toEqual({ method: 'POST', items: [{ id: '3', type: 'library' }] });
});

test('Trash purges a trashed library with the same item reference', async ({ page }) => {
	const state = await setup(page);
	state.items = [closedLibrary];
	await page.goto('/others/trash');
	await page.getByRole('checkbox', { name: 'Select Closed library', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Delete selected permanently', exact: true }).click(), true, (message: string) => {
		expect(message).toBe('Permanently delete 1 item(s)? This cannot be undone.');
	});
	await expect(page.getByTestId('trash-row')).toHaveCount(0);
	await expect(page.getByText('Permanently deleted 1 item(s).', { exact: true })).toBeVisible();
	expect(state.actions[0]).toEqual({ method: 'DELETE', items: [{ id: '3', type: 'library' }] });
});

// A book whose library is in Trash opens the decision dialog before any restore request leaves the client.
test('Trash restores the library too when the library decision asks for it', async ({ page }) => {
	const state = await setup(page);
	state.items = [orphanedBook, closedLibrary];
	await page.goto('/others/trash');
	const dialog = page.getByRole('dialog', { name: 'Library in Trash', exact: true });
	await page.getByRole('checkbox', { name: 'Select Orphaned book', exact: true }).check();
	await page.getByRole('button', { name: 'Restore selected', exact: true }).click();
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('radio', { name: 'Restore the Library Too', exact: true })).toBeChecked();
	await expect(dialog.getByRole('radio', { name: 'Move the Book to Another Library', exact: true })).not.toBeChecked();
	await dialog.getByRole('button', { name: 'Restore', exact: true }).click();
	await expect(dialog).toBeHidden();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	expect(state.actions[0]).toEqual({ method: 'POST', items: [{ id: '9', type: 'book' }], library: { action: 'restore' } });
});

test('Trash moves the book to the chosen live library when the decision keeps the library trashed', async ({ page }) => {
	const state = await setup(page);
	state.items = [orphanedBook, closedLibrary];
	await page.goto('/others/trash');
	const dialog = page.getByRole('dialog', { name: 'Library in Trash', exact: true });
	await page.getByRole('checkbox', { name: 'Select Orphaned book', exact: true }).check();
	await page.getByRole('button', { name: 'Restore selected', exact: true }).click();
	await expect(dialog).toBeVisible();
	await dialog.getByRole('radio', { name: 'Move the Book to Another Library', exact: true }).check();
	const destination = dialog.getByRole('combobox', { name: 'Destination Library', exact: true });
	await expect(destination.getByRole('option', { name: 'Reading Room', exact: true })).toHaveCount(1);
	const confirm = dialog.getByRole('button', { name: 'Restore', exact: true });
	await expect(confirm).toBeDisabled();
	await destination.selectOption('7');
	await expect(confirm).toBeEnabled();
	await confirm.click();
	await expect(dialog).toBeHidden();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	expect(state.actions[0]).toEqual({ method: 'POST', items: [{ id: '9', type: 'book' }], library: { action: 'keep', id: 7 } });
});

test('Trash re-opens the library decision when the restore answers library_choice_required', async ({ page }) => {
	const state = await setup(page);
	// A stale listing hides the libraryTrashed hint, so the restore reaches the server undecided.
	state.items = [{ ...orphanedBook, libraryTrashed: false }];
	state.libraryChoiceRequired = true;
	await page.goto('/others/trash');
	const dialog = page.getByRole('dialog', { name: 'Library in Trash', exact: true });
	await page.getByRole('checkbox', { name: 'Select Orphaned book', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click());
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('alert')).toHaveText('Choose how to handle the library in Trash before restoring.');
	await expect(page.getByRole('alert')).toHaveCount(1);
	expect(state.actions[0]).toEqual({ method: 'POST', items: [{ id: '9', type: 'book' }] });
	// The reload that re-prompts keeps the reader's selection, so cancelling the dialog leaves it picked.
	await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(dialog).toBeHidden();
	await expect(page.getByRole('checkbox', { name: 'Select Orphaned book', exact: true })).toBeChecked();
	await expect(page.getByText('1 selected', { exact: true })).toBeVisible();

	state.libraryChoiceRequired = true;
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click());
	await expect(dialog).toBeVisible();
	await dialog.getByRole('button', { name: 'Restore', exact: true }).click();
	await expect(dialog).toBeHidden();
	await expect(page.getByTestId('trash-row')).toHaveCount(0);
	expect(state.actions[2]).toEqual({ method: 'POST', items: [{ id: '9', type: 'book' }], library: { action: 'restore' } });
});
