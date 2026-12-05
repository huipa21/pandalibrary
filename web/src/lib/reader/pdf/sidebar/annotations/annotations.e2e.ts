import AxeBuilder from '@axe-core/playwright';
import { autoConfirmInApp, confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import { expect, test, type Page } from '@playwright/test';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { resolve } from 'node:path';
import { build } from 'vite';
import { pdfFixture, pngFixture } from '../../../fixtures';

test.use({ serviceWorkers: 'block' });

const id = (n: number) => `0190f5c2-7a00-7000-8000-${String(n).padStart(12, '0')}`;
const rect = { x: 0.1, y: 0.2, width: 0.4, height: 0.05 };
const base = {
	book_id: 21, book_file_id: 31, position: 0, body_md: '',
	created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-02T10:00:00Z', deleted_at: null, rev: 1
};
const fullText = `First English mark 中文 ${'long content '.repeat(25)}ending`;
const commentBody = 'Original **comment** <img src=x onerror="window.__unsafe=1">';
const initialHighlights = [
	{ ...base, id: id(1), locator: { type: 'pdf', page: 1, rects: [rect] }, text: fullText, style: 'underline', color: '#000000', chapter: null, body_md: commentBody },
	{ ...base, id: id(2), locator: { type: 'pdf', page: 2, rects: [rect] }, position: 1, text: 'Second page strikeout', style: 'strikeout', color: 'pink', chapter: null },
	{ ...base, id: id(3), book_file_id: 32, locator: { type: 'pdf', page: 1 }, text: 'Other file mark', color: 'yellow', chapter: null },
	{ ...base, id: id(4), locator: { type: 'pdf', page: 1, rects: [{ ...rect, y: 0.1 }] }, text: 'Yellow highlight', style: 'highlight', color: 'yellow', chapter: null }
];
const bookmark = { ...base, id: id(21), locator: { type: 'pdf', page: 2 }, position: 1, label: 'Saved position', chapter: null };
// One selection across two pages: the page-2 part owns the body, so the list keeps a single comment entry.
const spanning = [
	{ ...base, id: id(41), locator: { type: 'pdf', page: 1, group: 'spanning', rects: [{ ...rect, y: 0.6 }] }, text: 'Spanning selection, first page', style: 'highlight', color: 'green', chapter: null },
	{ ...base, id: id(42), position: 1, locator: { type: 'pdf', page: 2, group: 'spanning', rects: [{ ...rect, y: 0.6 }] }, text: 'Spanning selection, second page', style: 'highlight', color: 'green', chapter: null, body_md: 'Spanning comment' }
];
const inserts = [
	{ ...base, id: id(31), locator: { type: 'pdf', page: 1, rect: { ...rect, y: 0.4 } }, kind: 'text', data: { text: 'Inserted 中文 text\nSecond line', color: '#112233', size: 0.02 } },
	{ ...base, id: id(32), locator: { type: 'pdf', page: 2, rect }, position: 1, kind: 'ink', data: { color: '#112233', width: 0.01, strokes: [[0.1, 0.2, 0.2, 0.23], [0.2, 0.2, 0.3, 0.24]] } },
	{ ...base, id: id(33), locator: { type: 'pdf', page: 2, rect: { ...rect, y: 0.4 } }, position: 1, kind: 'image', data: { asset: 'b'.repeat(64), media_type: 'image/png', width: 10, height: 10 } },
	{ ...base, id: id(34), book_file_id: 32, locator: { type: 'pdf', page: 1, rect }, kind: 'text', data: { text: 'Other file inserted text', color: '#112233', size: 0.02 } }
];

type Push = { entity: string; id: string; op: string; data: Record<string, unknown> };
async function setup(page: Page, options: { large?: boolean; width?: number; comment?: string; spanning?: boolean; pages?: number[]; deepLink?: string } = {}) {
	await page.setViewportSize({ width: options.width ?? 1280, height: 800 });
	const bytes = pdfFixture();
	const file = { id: 31, format: 'pdf', size_bytes: bytes.length, download_url: `/api/v1/books/21/files/31?v=${'a'.repeat(64)}` };
	const book = {
		id: 21, library_id: 1, title: 'Annotation fixture', sort_title: 'Annotation fixture', subtitle: null,
		description: null, language: 'en', publisher: null, published_date: null, page_count: null,
		cover_url: null, cover_source: null, authors: [], series: null, tags: [], identifiers: [],
		files: [file], field_sources: [], created_at: base.created_at, updated_at: base.updated_at
	};
	const many = Array.from({ length: 600 }, (_, index) => ({
		...base, id: id(1000 + index),
		locator: { type: 'pdf', page: 1, rects: [{ ...rect, y: index / 700 }] },
		text: `Virtual entry ${String(index).padStart(3, '0')}`, color: 'yellow', chapter: null
	}));
	const onKeptPage = (row: { locator: { page?: number } }) => !options.pages || options.pages.includes(row.locator.page ?? -1);
	const state = {
		pushes: [] as Push[],
		cursor: 1,
		highlights: options.large
			? many
			: [...(options.spanning ? [...initialHighlights, ...spanning] : initialHighlights)]
				.filter(onKeptPage)
				.map((row) => options.comment !== undefined && row.id === id(1) ? { ...row, body_md: options.comment } : row),
		inserts: options.large ? [] : inserts.filter(onKeptPage).map((row) => ({ ...row }))
	};
	await page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		if (path === '/api/v1/setup') return route.fulfill({ json: { required: false } });
		if (path === '/api/v1/auth/me') return route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' } } });
		if (path === '/api/v1/books/21') return route.fulfill({ json: { book } });
		if (path === '/api/v1/books/21/files/31') return route.fulfill({ contentType: 'application/octet-stream', body: bytes });
		if (path === '/api/v1/me/books/21') return route.fulfill({ json: {
			user_book: null, progress: null, highlights: state.highlights,
			bookmarks: options.large ? [] : [bookmark], page_annotations: state.inserts
		} });
		if (path === '/api/v1/me/settings') return route.fulfill({ json: { settings: [
			{ key: 'reader.pdf', value: { pdfLayout: 'single', pdfZoom: 'page-fit' }, updated_at: base.updated_at, rev: 1 }
		] } });
		if (path === '/api/v1/sync/pull') {
			const since = Number(new URL(route.request().url()).searchParams.get('cursor') ?? 0);
			return route.fulfill({ json: {
				cursor: state.cursor, user_books: [], reading_progress: [], highlights: [], bookmarks: [],
				page_annotations: state.inserts.filter((row) => row.rev > since), user_settings: []
			} });
		}
		if (path === '/api/v1/sync/push') {
			const { mutations } = route.request().postDataJSON();
			state.pushes.push(...mutations);
			for (const mutation of mutations) {
				if (mutation.entity !== 'page_annotations') continue;
				const index = state.inserts.findIndex((row) => row.id === mutation.id);
				if (index < 0) throw new Error('The fixture only updates existing page annotations.');
				const updatedAt = new Date(mutation.updated_at).toISOString();
				state.inserts[index] = {
					...state.inserts[index], ...(mutation.op === 'upsert' ? mutation.data : {}),
					rev: ++state.cursor, updated_at: updatedAt, deleted_at: mutation.op === 'delete' ? updatedAt : null
				};
			}
			return route.fulfill({ json: { results: mutations.map((_: unknown, index: number) => ({ index, status: 'applied' })) } });
		}
		if (path.includes('/annotation-assets/')) {
			return route.fulfill({ contentType: 'image/png', body: pngFixture(10, 10, [200, 30, 20]) });
		}
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	await autoConfirmInApp(page);
	await page.goto(options.deepLink ? `/read/21/31?${options.deepLink}` : '/read/21/31');
	if (options.deepLink) await expect(page.locator('.reader-pdf-text').first()).toBeVisible();
	else await expect(page.locator('.reader-pdf-text').first()).toContainText('First PDF page text');
	const tab = page.getByRole('tab', { name: 'Annotations', exact: true });
	if (options.deepLink) await expect(tab).toHaveAttribute('aria-selected', 'true');
	else await tab.click();
	await expect(panel(page)).toBeVisible();
	return state;
}

const panel = (page: Page) => page.getByRole('tabpanel', { name: 'Annotations', exact: true });
const entry = (page: Page, n: number) => panel(page).locator(`[data-panel-entry="${id(n)}"]`);
const outline = (page: Page, n: number) => page.locator(`.pv-annotation-selection[data-annotation-selected="${id(n)}"]`);

test('shows compact rows for every annotation kind, without categories or bookmarks, and searches all text', async ({ page }) => {
	await setup(page);
	const drawer = panel(page);
	await expect(drawer.getByText('6 annotations')).toBeVisible();
	await expect(drawer.getByRole('group', { name: 'Annotation Type' })).toHaveCount(0);
	await expect(drawer.locator('.rp7-content > .rp7-list > [data-panel-entry]')).toHaveCount(6);
	await expect(entry(page, 4).locator('.rp7-swatch')).toHaveClass(/rp7-fill/);
	await expect(entry(page, 4).locator('.rp7-swatch')).toHaveCSS('background-color', 'rgb(250, 204, 21)');
	// A passage carrying a body is one Comment row tinted by its annotation colour.
	await expect(entry(page, 1)).toHaveAttribute('data-panel-kind', 'comment');
	await expect(entry(page, 1).locator('.rp7-swatch')).toHaveClass(/rp7-note-swatch/);
	await expect(entry(page, 1).locator('.rp7-swatch')).toHaveCSS('background-color', 'rgb(255, 243, 175)');
	await expect(entry(page, 1).locator('.rp7-swatch')).not.toHaveClass(/rp7-line/);
	await expect(entry(page, 2).locator('.rp7-swatch')).toHaveClass(/rp7-line/);
	await expect(entry(page, 2).locator('.rp7-swatch')).toHaveCSS('color', 'rgb(244, 114, 182)');
	await expect(entry(page, 31)).toContainText('Inserted 中文 text');
	await expect(entry(page, 32)).toContainText('Drawing');
	await expect(entry(page, 33)).toContainText('Image');
	await expect(entry(page, 1).locator('.rp7-comment')).toHaveText('Original comment');
	await expect(entry(page, 1).locator('.rp7-page')).toHaveText('p. 1');
	await expect(entry(page, 1).locator('time')).toHaveAttribute('title', base.created_at);
	expect((await entry(page, 1).boundingBox())?.height).toBe(56);
	await expect(drawer.locator(`[data-panel-entry="${id(21)}"]`)).toHaveCount(0);
	// Rows from another file never reach this list, not even read-only ones.
	await expect(drawer.locator(`[data-panel-entry="${id(3)}"]`)).toHaveCount(0);
	await expect(drawer.locator(`[data-panel-entry="${id(34)}"]`)).toHaveCount(0);
	await drawer.getByRole('searchbox').fill('other file inserted');
	await expect(drawer.getByText('No annotations match your search.')).toBeVisible();
	await drawer.getByRole('searchbox').fill('STRIKEOUT');
	await expect(drawer.locator('[data-panel-entry]')).toHaveCount(1);
	await expect(entry(page, 2)).toBeVisible();
	await drawer.getByRole('searchbox').fill('中文');
	await expect(drawer.locator('[data-panel-entry]')).toHaveCount(2);
	await drawer.getByRole('searchbox').fill('Original comment');
	await expect(entry(page, 1)).toBeVisible();
	await drawer.getByRole('searchbox').fill('not found');
	await expect(drawer.getByText('No annotations match your search.')).toBeVisible();
});

test('a ?highlight= deep link opens the annotations tab, selects the row and outlines it', async ({ page }) => {
	await setup(page, { deepLink: `highlight=${id(2)}` });
	await expect(page.getByRole('textbox', { name: 'Page 2 of 2', exact: true })).toHaveValue('2');
	await expect(entry(page, 2)).toHaveAttribute('data-panel-selected', '');
	await expect(entry(page, 2).locator('[data-panel-jump]')).toBeFocused();
	await expect(outline(page, 2)).toBeVisible();
	// A page change moves the selection to the nearest row on the new page and repaints the outline.
	await page.locator('#reader-surface').focus();
	await page.keyboard.press('PageUp');
	await expect(page.getByRole('textbox', { name: 'Page 1 of 2', exact: true })).toHaveValue('1');
	await expect(panel(page).locator('[data-panel-selected]')).toHaveCount(1);
	const selected = await panel(page).locator('[data-panel-selected]').getAttribute('data-panel-entry');
	await expect(entry(page, 2)).not.toHaveAttribute('data-panel-selected', '');
	await expect(page.locator(`.pv-annotation-selection[data-annotation-selected="${selected}"]`)).toBeVisible();
});

test('a ?annotation= deep link selects an inserted annotation', async ({ page }) => {
	await setup(page, { deepLink: `annotation=${id(32)}` });
	await expect(entry(page, 32)).toHaveAttribute('data-panel-selected', '');
	await expect(entry(page, 32).locator('[data-panel-jump]')).toBeFocused();
	await expect(outline(page, 32)).toBeVisible();
});

test('a page without annotations keeps the last selection', async ({ page }) => {
	await setup(page, { deepLink: `highlight=${id(2)}`, pages: [2] });
	await expect(entry(page, 2)).toHaveAttribute('data-panel-selected', '');
	await page.locator('#reader-surface').focus();
	await page.keyboard.press('PageUp');
	await expect(page.getByRole('textbox', { name: 'Page 1 of 2', exact: true })).toHaveValue('1');
	// Nothing on page 1 to follow, so the row the reader last pointed at stays selected.
	await expect(entry(page, 2)).toHaveAttribute('data-panel-selected', '');
	await expect(panel(page).locator('[data-panel-selected]')).toHaveCount(1);
	await expect(page.locator('.pv-annotation-selection')).toHaveCount(0);
});

test('two-step deletion resets on blur and timeout, announces, and can be undone', async ({ page }) => {
	const state = await setup(page);
	const remove = entry(page, 2).locator('[data-rp7-delete]');
	await remove.click();
	await expect(remove).toHaveText('Delete?');
	await expect(entry(page, 2)).toBeVisible();
	await page.getByRole('searchbox').focus();
	await expect(remove).not.toHaveText('Delete?');
	await remove.click();
	await expect(remove).toHaveText('Delete?');
	await expect(remove).not.toHaveText('Delete?', { timeout: 4500 });
	await remove.click();
	await remove.click();
	await expect(entry(page, 2)).toHaveCount(0);
	await expect(panel(page).getByRole('status')).toContainText('Annotation deleted.');
	await expect.poll(() => state.pushes.some((row) => row.entity === 'highlights' && row.id === id(2) && row.op === 'delete')).toBe(true);
	await panel(page).getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(entry(page, 2).locator('.rp7-excerpt')).toHaveText('Second page strikeout');

	const deleteInsert = entry(page, 31).locator('[data-rp7-delete]');
	await deleteInsert.click();
	await deleteInsert.click();
	await expect(entry(page, 31)).toHaveCount(0);
	await expect.poll(() => state.pushes.some((row) => row.entity === 'page_annotations' && row.id === id(31) && row.op === 'delete')).toBe(true);
});

test('a comment row deletes once, confirmed as a comment delete, and restores every page part', async ({ page }) => {
	const state = await setup(page);
	await page.removeLocatorHandler(page.locator('#app-confirmation'));
	await confirmInApp(page, () => entry(page, 1).locator('[data-rp7-delete]').click(), false, (message) => {
		expect(message).toBe('Delete this comment and its highlight?');
	});
	await expect(entry(page, 1).locator('.rp7-comment')).toHaveText('Original comment');
	await confirmInApp(page, () => entry(page, 1).locator('[data-rp7-delete]').click(), true, (message) => {
		expect(message).toBe('Delete this comment and its highlight?');
	});
	await expect(entry(page, 1)).toHaveCount(0);
	await expect.poll(() => state.pushes.some((row) => row.entity === 'highlights' && row.id === id(1) && row.op === 'delete')).toBe(true);
	await panel(page).getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(entry(page, 1).locator('.rp7-comment')).toHaveText('Original comment');
});

test('a comment selection across two pages is one entry, and deleting it removes every part', async ({ page }) => {
	const state = await setup(page, { spanning: true });
	const drawer = panel(page);
	await expect(drawer.getByText('7 annotations')).toBeVisible();
	// Both parts collapse into the comment that owns them, labelled by the page of the part that carries the body.
	await expect(drawer.locator('.rp7-content > .rp7-list > [data-panel-entry]')).toHaveCount(7);
	const row = entry(page, 42);
	await expect(row).toHaveAttribute('data-panel-kind', 'comment');
	await expect(row.locator('.rp7-page')).toHaveText('p. 2');
	await expect(row.locator('.rp7-comment')).toHaveText('Spanning comment');
	await expect(entry(page, 41)).toHaveCount(0);
	await row.locator('[data-rp7-delete]').click();
	await expect(row).toHaveCount(0);
	await expect.poll(() => state.pushes.filter((push) => push.entity === 'highlights' && push.op === 'delete')
		.map((push) => push.id).sort()).toEqual([id(41), id(42)]);
	await panel(page).getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(row.locator('.rp7-comment')).toHaveText('Spanning comment');
});

test('a row delete is two-step, and a row jump collapses the overlay but keeps the outline', async ({ page }) => {
	const state = await setup(page, { width: 800 });
	const remove = entry(page, 31).locator('[data-rp7-delete]');
	await remove.click();
	await expect(remove).toHaveText('Delete?');
	await expect(entry(page, 31)).toBeVisible();
	await remove.click();
	await expect(entry(page, 31)).toHaveCount(0);
	await expect.poll(() => state.pushes.some((row) => row.entity === 'page_annotations' && row.id === id(31) && row.op === 'delete')).toBe(true);

	await entry(page, 2).locator('[data-panel-jump]').click();
	await expect(panel(page)).toHaveCount(0);
	await expect(page.getByRole('textbox', { name: 'Page 2 of 2', exact: true })).toHaveValue('2');
	// The selection outlives the overlay, so its page outline stays painted after the sidebar closes.
	await expect(outline(page, 2)).toBeVisible();
});

test('a failed delete restores the row, its selection and reports the error in the panel', async ({ page }) => {
	await setup(page);
	await entry(page, 31).locator('[data-panel-jump]').click();
	await expect(entry(page, 31)).toHaveAttribute('data-panel-selected', '');
	await page.evaluate(() => {
		const add = IDBObjectStore.prototype.add;
		IDBObjectStore.prototype.add = function (value, key) {
			if (this.name === 'outbox') throw new DOMException('Simulated storage failure', 'QuotaExceededError');
			return key === undefined ? add.call(this, value) : add.call(this, value, key);
		};
	});
	const remove = entry(page, 31).locator('[data-rp7-delete]');
	await remove.click();
	await remove.click();
	await expect(panel(page).getByRole('alert')).toContainText('A change could not be saved.');
	await expect(remove).toBeEnabled();
	await expect(entry(page, 31)).toBeVisible();
	await expect(entry(page, 31)).toHaveAttribute('data-panel-selected', '');
});

test('opening a comment marker opens only the inline popover and focuses its textbox', async ({ page }) => {
	await setup(page);
	await panel(page).getByRole('searchbox').fill('not present');
	await expect(entry(page, 1)).toHaveCount(0);
	await page.locator(`.pv-mark-comment[data-annotation-id="${id(1)}"]`).click();
	const popover = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(popover).toBeVisible();
	await expect(popover.getByRole('textbox')).toBeFocused();
	await expect(popover.getByRole('textbox')).toHaveValue(commentBody);
	// The marker click belongs to the popover alone: the sidebar must not reveal the entry behind the filter.
	await expect(panel(page).getByRole('searchbox')).toHaveValue('not present');
	await expect(entry(page, 1)).toHaveCount(0);
	// A second dialog would mean something besides the popover answered the same marker.
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true })).toHaveCount(1);
});

test('note and insert reveals clear a hiding search, select their rows and are followed by page', async ({ page }) => {
	test.setTimeout(90_000);
	const result = await build({
		configFile: false,
		plugins: [
			svelte(),
			{
				name: 'annotations-fixture-navigation',
				resolveId: (source) => source === '$app/navigation' ? '\0rp7-navigation' : null,
				load: (id) => id === '\0rp7-navigation'
					? 'export function goto() { throw new Error("Unexpected navigation in reveal fixture"); }' : null
			}
		],
		resolve: { alias: [{ find: '#lib', replacement: resolve('src/lib') }] },
		build: {
			target: 'esnext', write: false,
			lib: { entry: resolve('src/lib/reader/pdf/sidebar/annotations/annotations-fixture.ts'), formats: ['es'] },
			rolldownOptions: { output: { codeSplitting: false } }
		}
	});
	const outputs = (Array.isArray(result) ? result : [result]).flatMap((item) => {
		if (!('output' in item)) throw new Error('Unexpected reveal fixture build result.');
		return item.output;
	});
	const script = outputs.find((item) => item.type === 'chunk' && item.isEntry);
	const css = outputs.find((item) => item.type === 'asset' && item.fileName.endsWith('.css'));
	if (!script || script.type !== 'chunk' || !css || css.type !== 'asset') throw new Error('Missing reveal fixture output.');
	await setup(page);
	await page.route('**/rp7-reveal-fixture', (route) => route.fulfill({
		contentType: 'text/html',
		body: '<!doctype html><html lang="en"><head><title>Reveal</title></head><body><div id="rp7-root"></div></body></html>'
	}));
	await page.goto('/rp7-reveal-fixture');
	await page.addStyleTag({ content: typeof css.source === 'string' ? css.source : Buffer.from(css.source).toString('utf8') });
	await page.addScriptTag({ content: script.code, type: 'module' });
	await expect(page.getByRole('alert')).toHaveCount(0);
	await expect(panel(page).getByText('6 annotations')).toBeVisible();
	for (const item of [
		{ kind: 'mark', target: 1 },
		{ kind: 'insert', target: 31 }
	] as const) {
		await panel(page).getByRole('searchbox').fill('hides this entry');
		await page.evaluate((detail) => window.dispatchEvent(new CustomEvent('rp7-reveal', { detail })),
			{ kind: item.kind, id: id(item.target) });
		await expect(panel(page).getByRole('searchbox')).toHaveValue('');
		await expect(entry(page, item.target).locator('[data-panel-jump]')).toBeFocused();
		await expect(entry(page, item.target)).toHaveClass(/rp7-entry-selected/);
		await expect(panel(page).locator('[data-panel-selected]')).toHaveCount(1);
	}
	// Reading position drives the selection: a page change moves it to the nearest row on that page,
	// and a page with no rows at all keeps the last selection instead of clearing it.
	await page.evaluate(() => window.dispatchEvent(new CustomEvent('rp7-follow', { detail: { page: 2, offset: 0.4 } })));
	await expect(entry(page, 33)).toHaveAttribute('data-panel-selected', '');
	await expect(panel(page).locator('[data-panel-selected]')).toHaveCount(1);
	await page.evaluate(() => window.dispatchEvent(new CustomEvent('rp7-follow', { detail: { page: 9, offset: 0 } })));
	await expect(entry(page, 33)).toHaveAttribute('data-panel-selected', '');
	// An unknown id is not a reveal: the current selection survives it untouched.
	await page.evaluate((id) => window.dispatchEvent(new CustomEvent('rp7-reveal', { detail: { kind: 'mark', id } })), id(12));
	await expect(entry(page, 33)).toHaveAttribute('data-panel-selected', '');
});

test('a reduced-motion page jump outlines the selection statically and collapses the overlay', async ({ page }) => {
	await page.emulateMedia({ reducedMotion: 'reduce' });
	await setup(page, { width: 800 });
	await entry(page, 31).locator('[data-panel-jump]').click();
	await expect(panel(page)).toHaveCount(0);
	await expect(outline(page, 31)).toBeVisible();
	await expect(outline(page, 31)).toHaveCSS('outline-style', 'solid');
});

test('deleting an insert offline queues the mutation and syncs it after reconnecting', async ({ page, context }) => {
	const state = await setup(page);
	await context.setOffline(true);
	const remove = entry(page, 31).locator('[data-rp7-delete]');
	await remove.click();
	await remove.click();
	await expect(entry(page, 31)).toHaveCount(0);
	await expect(panel(page).getByRole('status')).toContainText('Annotation deleted.');
	await expect.poll(() => page.evaluate((annotationId) => new Promise<boolean>((resolve, reject) => {
		const request = indexedDB.open('pandalibrary-offline');
		request.onerror = () => reject(request.error);
		request.onsuccess = () => {
			const database = request.result;
			const transaction = database.transaction('outbox');
			const all = transaction.objectStore('outbox').getAll();
			transaction.oncomplete = () => {
				database.close();
				resolve(all.result.some((row) => row.status === 'pending' &&
					row.mutation.entity === 'page_annotations' && row.mutation.id === annotationId &&
					row.mutation.op === 'delete'));
			};
			transaction.onabort = () => { database.close(); reject(transaction.error); };
		};
	}), id(31))).toBe(true);
	await context.setOffline(false);
	await expect.poll(() => state.pushes.some((row) =>
		row.entity === 'page_annotations' && row.id === id(31) && row.op === 'delete')).toBe(true);
});

test('a 600-entry list stays windowed while scrolling and keyboarding', async ({ page }) => {
	await setup(page, { large: true });
	await expect(panel(page).getByText('600 annotations')).toBeVisible();
	const rows = panel(page).locator('[data-panel-entry]');
	expect(await rows.count()).toBeLessThanOrEqual(80);
	const scroller = panel(page).locator('.rp7-content');
	await scroller.evaluate((element) => { element.scrollTop = 300 * 56; });
	await expect(entry(page, 1300)).toBeVisible();
	expect(await rows.count()).toBeLessThanOrEqual(80);
	const lastVisible = rows.last();
	const lastId = await lastVisible.getAttribute('data-panel-entry');
	if (!lastId) throw new Error('Missing virtualized entry id');
	await lastVisible.locator('[data-rp7-delete]').focus();
	await page.keyboard.press('Tab');
	await expect.poll(() => page.evaluate(() => document.activeElement?.closest('[data-panel-entry]')?.getAttribute('data-panel-entry'))).not.toBe(lastId);
	await scroller.evaluate((element) => { element.scrollTop = element.scrollHeight; });
	await expect(entry(page, 1599)).toBeVisible();
	expect(await rows.count()).toBeLessThanOrEqual(80);
});

test('annotations pane no longer offers standalone book notes', async ({ page }) => {
	await setup(page);
	await expect(panel(page).getByRole('region', { name: 'Book notes' })).toHaveCount(0);
	await expect(panel(page).getByRole('button', { name: 'Add book note' })).toHaveCount(0);
	await expect(panel(page).getByRole('button', { name: 'Add comment', exact: true })).toHaveCount(0);
});

for (const theme of ['light', 'dark']) {
	test(`annotations sidebar is axe clean in ${theme} mode`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await setup(page);
		expect((await new AxeBuilder({ page }).include('.pv-sidebar').analyze()).violations).toEqual([]);
	});
}
