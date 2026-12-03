import { expect, test, type Page } from '@playwright/test';
import { confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import type { TrashItem, TrashReference } from './api.js';

const key = ({ type, id }: TrashReference) => JSON.stringify([type, id]);

const initial: TrashItem[] = [
	{ id: '1', type: 'book', title: 'Deleted book', subtitle: 'An author', deletedAt: '2026-11-15T10:30:00Z' },
	{ id: '2', type: 'format', title: 'deleted-book.pdf', deletedAt: '2026-11-14T08:05:00Z' },
	{ id: '1', type: 'wordbook', title: 'Deleted wordbook', deletedAt: '2026-11-13T00:00:00Z' },
	{ id: 'entry:7', type: 'word', title: 'Deleted word', restoreTo: 'Vocabulary', deletedAt: '2026-11-12T00:00:00Z', color: 'chartreuse' },
	{ id: 'highlight:3', type: 'highlight', title: 'Deleted highlight', deletedAt: '2026-10-02T12:00:00Z', color: 'teal' },
	{ id: 'note:1', type: 'note', title: 'Deleted annotation', subtitle: 'A book', deletedAt: '2026-10-01T09:00:00Z', color: '#60a5fa' },
	{ id: 'review:42', type: 'review', title: 'Old review', deletedAt: '2026-10-01T00:00:00Z' }
];

async function setup(page: Page, options: { timeZone?: string } = {}) {
	const state = { items: [...initial], failAction: false, errorStatus: 503, errorDetail: 'Unavailable', actions: [] as { method: string; items: TrashReference[] }[] };
	await page.route('**/api/v1/**', async (route) => {
		const request = route.request();
		const url = new URL(request.url());
		const path = url.pathname.replace('/api/v1', '');
		if (path === '/setup') return route.fulfill({ json: { required: false } });
		if (path === '/display') return route.fulfill({ json: {
			version: 1, time_zone: options.timeZone ?? 'auto',
			date_format: { kind: 'preset', id: 'iso' },
			time_format: { kind: 'preset', id: '24h_seconds' }
		} });
		if (path === '/auth/me') return route.fulfill({ json: {
			user: { id: 1, username: 'reader', display_name: 'Reader', role: 'admin', locale: 'en' }
		} });
		if (path === '/sync/pull') return route.fulfill({ json: {
			cursor: 0, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: []
		} });
		if (path.startsWith('/trash')) {
			if (request.method() !== 'GET') {
				const { items } = request.postDataJSON() as { items: TrashReference[] };
				state.actions.push({ method: request.method(), items });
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

test('Trash toolbar orders select, search and filter controls and filters by repeated detail types', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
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
	await page.goto('/trash');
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
	await page.goto('/trash');
	const { panel } = await openFilters(page);
	await panel.getByRole('checkbox', { name: 'Notes', exact: true }).check();
	await page.keyboard.press('Escape');
	const search = page.getByRole('searchbox', { name: 'Search Trash' });
	await search.fill('annotation');
	await page.getByRole('search', { name: 'Search Trash', exact: true }).getByRole('button', { name: 'Search', exact: true }).click();
	await expect(page.getByTestId('trash-row')).toHaveCount(1);
	await expect(page.getByTestId('trash-row')).toContainText('Deleted annotation');
	await page.getByRole('button', { name: 'Clear search', exact: true }).click();
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
});

test('Trash restores mixed selections from the header and permanently deletes a typed group', async ({ page }) => {
	const state = await setup(page);
	await page.goto('/trash');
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
	await page.goto('/trash');
	const header = page.locator('.trash-toolbar');
	const boxes = page.getByTestId('trash-row').getByRole('checkbox');
	await expect(boxes).toHaveCount(7);
	const wordbookRow = page.getByTestId('trash-row').filter({ hasText: 'Deleted wordbook' });
	const wordbook = page.getByRole('checkbox', { name: 'Select Deleted wordbook', exact: true });
	await expect(wordbook).toHaveCSS('opacity', '0');
	await expect(header.getByRole('button', { name: 'Restore selected', exact: true })).toHaveCount(0);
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
	await expect(header.getByRole('button', { name: 'Restore selected', exact: true })).toHaveCount(0);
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
	await page.goto('/trash');
	const selectAll = page.getByRole('checkbox', { name: 'Select all results', exact: true });
	await expect(selectAll).toBeVisible();
	await expect(selectAll).toBeEnabled();
	await expect(selectAll).not.toBeChecked();
	await expect(selectAll).toHaveJSProperty('indeterminate', false);
	await expect(page.getByRole('button', { name: 'Restore selected', exact: true })).toHaveCount(0);
	await page.getByRole('checkbox', { name: 'Select Deleted wordbook', exact: true }).check();
	await expect(selectAll).toHaveJSProperty('indeterminate', true);
	await selectAll.check();
	await expect(selectAll).toBeChecked();
	await expect(selectAll).toHaveJSProperty('indeterminate', false);
	await expect(page.getByText('7 selected', { exact: true })).toBeVisible();
	for (const box of await page.getByTestId('trash-row').getByRole('checkbox').all()) await expect(box).toBeChecked();
	await selectAll.uncheck();
	await expect(page.getByText('7 selected', { exact: true })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Restore selected', exact: true })).toHaveCount(0);
	await expect(page.getByRole('button', { name: 'Delete selected permanently', exact: true })).toHaveCount(0);
	await page.getByTestId('trash-row').first().hover();
	await expect(page.getByRole('checkbox', { name: 'Select Deleted book', exact: true })).toHaveCSS('opacity', '1');
});

test('Trash restore confirmation names the destination wordbook of an entry', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	await page.getByRole('checkbox', { name: 'Select Deleted word', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click(), true, (message: string) => {
		expect(message).toContain('Deleted word');
		expect(message).toContain('Vocabulary');
	});
	await expect(page.getByTestId('trash-row')).toHaveCount(6);
});

test('Trash clears the success notice when the filters change or reset', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	await page.getByRole('checkbox', { name: 'Select Deleted word', exact: true }).check();
	const notice = page.getByText('Restored 1 item(s).', { exact: true });
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click());
	await expect(notice).toBeVisible();
	let { panel } = await openFilters(page);
	await panel.getByRole('checkbox', { name: 'Notes', exact: true }).check();
	await expect(notice).toHaveCount(0);
	await expect(page.getByTestId('trash-row')).toHaveCount(2);
	await page.keyboard.press('Escape');
	await expect(panel).toBeHidden();
	await page.getByRole('checkbox', { name: 'Select Deleted annotation', exact: true }).check();
	await confirmInApp(page, () => page.getByRole('button', { name: 'Restore selected', exact: true }).click());
	await expect(notice).toBeVisible();
	({ panel } = await openFilters(page));
	await panel.getByRole('button', { name: 'All Types', exact: true }).click();
	await expect(notice).toHaveCount(0);
	await expect(page.getByTestId('trash-row')).toHaveCount(5);
});

test('Trash groups months with the display time zone used by row dates', async ({ page }) => {
	const state = await setup(page, { timeZone: 'Pacific/Kiritimati' });
	state.items = [{ id: 'note:9', type: 'note', title: 'Late October note', deletedAt: '2026-10-31T12:00:00Z' }];
	await page.goto('/trash');
	await expect(page.getByTestId('trash-row').locator('.item-date')).toHaveText('2026-11-01');
	await expect(page.locator('.trash-month h2')).toHaveText('November 2026');
});

test('Trash rows show the deletion date, time, detail tag and subtitle without row actions', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	const book = page.getByTestId('trash-row').filter({ hasText: 'Deleted book' });
	await expect(book.locator('.item-meta .item-date')).toHaveText(/2026/);
	await expect(book.locator('.item-meta .item-time')).toHaveText(/\d{1,2}:\d{2}/);
	await expect(book.locator('.item-date')).not.toHaveText(await book.locator('.item-time').innerText());
	await expect(book.locator('.type-badge')).toHaveText('Book');
	await expect(book.locator('.subtitle')).toHaveText('An author');
	await expect(book.locator('.color-swatch')).toHaveCount(0);
	await expect(book.getByRole('button')).toHaveCount(0);
	await expect(page.getByTestId('trash-row').filter({ hasText: 'deleted-book.pdf' }).locator('.type-badge')).toHaveText('Format');
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Deleted highlight' }).locator('.type-badge')).toHaveText('Highlight');
	await expect(page.getByTestId('trash-row').filter({ hasText: 'Old review' }).locator('.type-badge')).toHaveText('Review');
});

test('Trash rows name the restore target when it differs from the subtitle and paint resolved tints', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	const word = page.getByTestId('trash-row').filter({ has: page.getByText('Deleted word', { exact: true }) });
	await expect(word.locator('.subtitle')).toHaveCount(0);
	await expect(word.locator('.restore-to')).toHaveText('From Vocabulary');
	await expect(word.locator('.color-swatch')).toHaveCount(0);
	const highlight = page.getByTestId('trash-row').filter({ hasText: 'Deleted highlight' });
	await expect(highlight.locator('.color-swatch')).toHaveCSS('background-color', 'rgb(20, 184, 166)');
	const note = page.getByTestId('trash-row').filter({ hasText: 'Deleted annotation' });
	await expect(note.locator('.subtitle')).toHaveText('A book');
	await expect(note.locator('.restore-to')).toHaveCount(0);
	await expect(note.locator('.color-swatch')).toHaveCSS('background-color', 'rgb(96, 165, 250)');
});

test('Trash hides a restore target that repeats the subtitle', async ({ page }) => {
	const state = await setup(page);
	state.items = [{ id: 'note:5', type: 'note', title: 'Repeated target', subtitle: 'A book', restoreTo: 'A book', deletedAt: '2026-10-01T00:00:00Z' }];
	await page.goto('/trash');
	const row = page.getByTestId('trash-row');
	await expect(row.locator('.subtitle')).toHaveText(['A book']);
	await expect(row.locator('.restore-to')).toHaveCount(0);
});

test('Trash rows keep the deletion time stacked under the date in one metadata cell', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	const row = page.getByTestId('trash-row').filter({ hasText: 'Deleted book' });
	const meta = row.locator('.item-meta');
	const badge = row.locator('.type-badge');
	const title = row.locator('.item-title');
	const select = row.locator('.trash-select');
	await expect(meta).toHaveCount(1);
	await expect(meta.locator('time')).toHaveCount(2);
	await expect(meta.locator('time').first()).toHaveClass(/\bitem-date\b/);
	await expect(meta.locator('time').last()).toHaveClass(/\bitem-time\b/);
	await expect(meta).toHaveCSS('flex-direction', 'column');
	await expect(select).toHaveCount(1);
	await expect(select).toHaveCSS('opacity', '0');

	async function boxes() {
		const [rowBox, selectBox, metaBox, dateBox, timeBox, badgeBox, titleBox] = await Promise.all(
			[row, select, meta, meta.locator('.item-date'), meta.locator('.item-time'), badge, title].map(async (locator) => {
				const box = await locator.boundingBox();
				if (!box) throw new Error('trash row part has no layout box');
				return box;
			})
		);
		return { rowBox, selectBox, metaBox, dateBox, timeBox, badgeBox, titleBox };
	}

	const wide = await boxes();
	expect(wide.timeBox.y).toBeGreaterThanOrEqual(wide.dateBox.y + wide.dateBox.height - 1);
	expect(Math.abs(wide.timeBox.x - wide.dateBox.x)).toBeLessThan(1);
	expect(wide.selectBox.width).toBeGreaterThanOrEqual(15);
	expect(wide.selectBox.x + wide.selectBox.width).toBeLessThanOrEqual(wide.metaBox.x);
	expect(wide.titleBox.x).toBeGreaterThanOrEqual(wide.metaBox.x + wide.metaBox.width);
	expect(wide.badgeBox.y).toBeLessThan(wide.rowBox.y + wide.rowBox.height / 2);
	expect(wide.badgeBox.x + wide.badgeBox.width).toBeLessThanOrEqual(wide.rowBox.x + wide.rowBox.width);

	await page.setViewportSize({ width: 400, height: 800 });
	const narrow = await boxes();
	expect(narrow.timeBox.y).toBeGreaterThanOrEqual(narrow.dateBox.y + narrow.dateBox.height - 1);
	expect(Math.abs(narrow.timeBox.x - narrow.dateBox.x)).toBeLessThan(1);
	expect(narrow.selectBox.x + narrow.selectBox.width).toBeLessThanOrEqual(narrow.metaBox.x);
	expect(narrow.titleBox.y).toBeGreaterThanOrEqual(narrow.metaBox.y + narrow.metaBox.height - 1);
	expect(narrow.titleBox.x + narrow.titleBox.width).toBeLessThanOrEqual(narrow.rowBox.x + narrow.rowBox.width);
	expect(narrow.badgeBox.y).toBeLessThan(narrow.rowBox.y + narrow.rowBox.height / 2);
	expect(narrow.badgeBox.x).toBeGreaterThan(narrow.metaBox.x + narrow.metaBox.width);
});

test('Trash overview counts every group and detail type', async ({ page }) => {
	await setup(page);
	await page.goto('/trash');
	const summary = page.locator('.trash-summary');
	await expect(summary.getByRole('heading', { level: 2, name: 'Trash Overview', exact: true })).toBeVisible();
	await expect(summary.getByText('7 deleted item(s)', { exact: true })).toBeVisible();
	for (const [label, count] of [['Book', '1'], ['Format', '1'], ['Wordbook', '1'], ['Word', '1'],
		['Highlight', '1'], ['Note', '1'], ['Review', '1'], ['Passage', '0']] as const) {
		const row = summary.locator('dt').filter({ hasText: new RegExp(`^${label}$`) }).locator('..');
		await expect(row.locator('dd')).toHaveText(count);
	}
	for (const group of ['Books', 'Wordbooks', 'Highlights', 'Notes']) {
		await expect(summary.getByRole('heading', { level: 3, name: group, exact: true })).toBeVisible();
	}
});

test('Trash explains review restore conflicts without losing the selected review', async ({ page }) => {
	const state = await setup(page);
	state.items = [{ id: 'review:42', type: 'review', title: 'Old review', deletedAt: '2026-10-01T00:00:00Z' }];
	state.failAction = true;
	state.errorStatus = 409;
	state.errorDetail = 'a review already exists for this book and user';
	await page.goto('/trash');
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
