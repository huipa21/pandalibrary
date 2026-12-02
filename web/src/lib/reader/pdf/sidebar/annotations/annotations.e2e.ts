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
	book_id: 21, book_file_id: 31, position: 0,
	created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-02T10:00:00Z', deleted_at: null, rev: 1
};
const fullText = `First English mark 中文 ${'long content '.repeat(25)}ending`;
const initialHighlights = [
	{ ...base, id: id(1), locator: { type: 'pdf', page: 1, rects: [rect] }, text: fullText, style: 'underline', color: '#000000', chapter: null },
	{ ...base, id: id(2), locator: { type: 'pdf', page: 2, rects: [rect] }, position: 1, text: 'Second page strikeout', style: 'strikeout', color: 'pink', chapter: null },
	{ ...base, id: id(3), book_file_id: 32, locator: { type: 'pdf', page: 1 }, text: 'Other file mark', color: 'yellow', chapter: null },
	{ ...base, id: id(4), locator: { type: 'pdf', page: 1, rects: [{ ...rect, y: 0.1 }] }, text: 'Yellow highlight', style: 'highlight', color: 'yellow', chapter: null }
];
const initialNotes = [
	{ ...base, id: id(11), highlight_id: id(1), body_md: 'Original **comment** <img src=x onerror="window.__unsafe=1">' },
	{ ...base, id: id(13), highlight_id: id(1), body_md: 'Second [comment](https://example.org)' },
	{ ...base, id: id(12), highlight_id: null, body_md: 'Book-level note' }
];
const bookmark = { ...base, id: id(21), locator: { type: 'pdf', page: 2 }, position: 1, label: 'Saved position', chapter: null };
// One selection across two pages: the note owns the page-2 part, the list keeps a single comment entry.
const spanning = [
	{ ...base, id: id(41), locator: { type: 'pdf', page: 1, group: 'spanning', rects: [{ ...rect, y: 0.6 }] }, text: 'Spanning selection, first page', style: 'highlight', color: 'green', chapter: null },
	{ ...base, id: id(42), position: 1, locator: { type: 'pdf', page: 2, group: 'spanning', rects: [{ ...rect, y: 0.6 }] }, text: 'Spanning selection, second page', style: 'highlight', color: 'green', chapter: null }
];
const spanningNote = { ...base, id: id(43), highlight_id: id(42), body_md: 'Spanning comment', color: 'green' };
const inserts = [
	{ ...base, id: id(31), locator: { type: 'pdf', page: 1, rect: { ...rect, y: 0.4 } }, kind: 'text', data: { text: 'Inserted 中文 text\nSecond line', color: '#112233', size: 0.02 } },
	{ ...base, id: id(32), locator: { type: 'pdf', page: 2, rect }, position: 1, kind: 'ink', data: { color: '#112233', width: 0.01, strokes: [[0.1, 0.2, 0.2, 0.23], [0.2, 0.2, 0.3, 0.24]] } },
	{ ...base, id: id(33), locator: { type: 'pdf', page: 2, rect: { ...rect, y: 0.4 } }, position: 1, kind: 'image', data: { asset: 'b'.repeat(64), media_type: 'image/png', width: 10, height: 10 } },
	{ ...base, id: id(34), book_file_id: 32, locator: { type: 'pdf', page: 1, rect }, kind: 'text', data: { text: 'Other file inserted text', color: '#112233', size: 0.02 } }
];

type Push = { entity: string; id: string; op: string; data: Record<string, unknown> };
async function setup(page: Page, options: { large?: boolean; splitOther?: boolean; failImage?: boolean; width?: number; notes?: typeof initialNotes; spanning?: boolean } = {}) {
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
	const state = {
		pushes: [] as Push[],
		failImage: options.failImage ?? false,
		cursor: 1,
		highlights: options.large
			? many.map((row, index) => options.splitOther && index >= 300 ? { ...row, book_file_id: 32 } : row)
			: options.spanning ? [...initialHighlights, ...spanning] : initialHighlights,
		notes: options.large ? [] : options.spanning ? [...(options.notes ?? initialNotes), spanningNote] : (options.notes ?? initialNotes),
		inserts: options.large ? [] : inserts.map((row) => ({ ...row }))
	};
	await page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		if (path === '/api/v1/setup') return route.fulfill({ json: { required: false } });
		if (path === '/api/v1/auth/me') return route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' } } });
		if (path === '/api/v1/books/21') return route.fulfill({ json: { book } });
		if (path === '/api/v1/books/21/files/31') return route.fulfill({ contentType: 'application/octet-stream', body: bytes });
		if (path === '/api/v1/me/books/21') return route.fulfill({ json: {
			user_book: null, progress: null, highlights: state.highlights, notes: state.notes,
			bookmarks: options.large ? [] : [bookmark], page_annotations: state.inserts
		} });
		if (path === '/api/v1/me/settings') return route.fulfill({ json: { settings: [
			{ key: 'reader.pdf', value: { pdfLayout: 'single', pdfZoom: 'page-fit' }, updated_at: base.updated_at, rev: 1 }
		] } });
		if (path === '/api/v1/sync/pull') {
			const since = Number(new URL(route.request().url()).searchParams.get('cursor') ?? 0);
			return route.fulfill({ json: {
				cursor: state.cursor, user_books: [], reading_progress: [], highlights: [], notes: [], bookmarks: [],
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
			return state.failImage
				? route.fulfill({ status: 404, json: { title: 'Not Found', status: 404 } })
				: route.fulfill({ contentType: 'image/png', body: pngFixture(10, 10, [200, 30, 20]) });
		}
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	await autoConfirmInApp(page);
	await page.goto('/read/21/31');
	await expect(page.locator('.reader-pdf-text').first()).toContainText('First PDF page text');
	await page.getByRole('tab', { name: 'Annotations', exact: true }).click();
	await expect(panel(page)).toBeVisible();
	return state;
}

const panel = (page: Page) => page.getByRole('tabpanel', { name: 'Annotations', exact: true });
const entry = (page: Page, n: number) => panel(page).locator(`[data-panel-entry="${id(n)}"]`);
const expand = (page: Page, n: number) => entry(page, n).locator('[data-rp7-expand]');
const detail = (page: Page) => page.locator('dialog.rp7-dialog');

test('shows compact rows for every annotation kind, without categories or bookmarks, and searches all text', async ({ page }) => {
	await setup(page);
	const drawer = panel(page);
	await expect(drawer.getByText('6 annotations')).toBeVisible();
	await expect(drawer.getByRole('group', { name: 'Annotation Type' })).toHaveCount(0);
	await expect(drawer.locator('.rp7-content > .rp7-list > [data-panel-entry]')).toHaveCount(6);
	await expect(entry(page, 4).locator('.rp7-swatch')).toHaveClass(/rp7-fill/);
	await expect(entry(page, 4).locator('.rp7-swatch')).toHaveCSS('background-color', 'rgb(250, 204, 21)');
	// A highlighted passage carrying comments is one Comment row tinted by its first note.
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
	await drawer.getByText('Other Files (2)').click();
	await expect(entry(page, 3).locator('[data-panel-jump]')).toBeDisabled();
	await expect(expand(page, 3)).toBeEnabled();
	await expect(entry(page, 34).locator('[data-panel-jump]')).toBeDisabled();
	await expect(entry(page, 34).locator('[data-rp7-delete]')).toHaveCount(0);
	await expand(page, 34).click();
	await expect(detail(page).locator('.rp7-full-text')).toHaveText('Other file inserted text');
	await expect(detail(page).getByRole('button', { name: 'Go to page' })).toHaveCount(0);
	await expect(detail(page).locator('[data-rp7-delete]')).toHaveCount(0);
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await drawer.getByRole('searchbox').fill('other file inserted');
	await expect(entry(page, 34)).toBeVisible();
	await expect(drawer.getByText('No annotations match your search.')).toHaveCount(0);
	await drawer.getByRole('searchbox').fill('STRIKEOUT');
	await expect(drawer.locator('[data-panel-entry]')).toHaveCount(1);
	await expect(entry(page, 2)).toBeVisible();
	await drawer.getByRole('searchbox').fill('中文');
	await expect(drawer.locator('[data-panel-entry]')).toHaveCount(2);
	await drawer.getByRole('searchbox').fill('Second comment');
	await expect(entry(page, 1)).toBeVisible();
	await drawer.getByRole('searchbox').fill('not found');
	await expect(drawer.getByText('No annotations match your search.')).toBeVisible();
});

test('row Edit precedes Delete and opens comment editing without Markdown', async ({ page }) => {
	const state = await setup(page);
	const row = entry(page, 4);
	const edit = row.locator('[data-rp7-edit]');
	await expect(edit).toBeVisible();
	expect(await edit.evaluate((button) => button.nextElementSibling?.hasAttribute('data-rp7-delete'))).toBe(true);
	await edit.click();
	const dialog = detail(page);
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('textbox')).toBeVisible();
	await expect(dialog.locator('.cm-editor, .reader-note-preview')).toHaveCount(0);
	await dialog.getByRole('textbox').fill('A plain **comment**');
	await dialog.getByRole('button', { name: 'Save note' }).click();
	await expect.poll(() => state.pushes.some((row) =>
		row.entity === 'notes' && row.data.highlight_id === id(4) && row.data.body_md === 'A plain **comment**'
	)).toBe(true);
	await dialog.getByRole('button', { name: 'Close annotation details' }).click();
	await expect(edit).toBeFocused();
});

test('row Edit updates inserted text without changing its rectangle', async ({ page }) => {
	const state = await setup(page);
	await entry(page, 31).locator('[data-rp7-edit]').click();
	await detail(page).getByRole('textbox', { name: 'Text', exact: true }).fill('Edited inserted text');
	await detail(page).getByRole('button', { name: 'Done', exact: true }).click();
	await expect.poll(() => state.pushes.find((row) =>
		row.entity === 'page_annotations' && row.id === id(31) && row.op === 'upsert'
	)?.data).toMatchObject({
		locator: inserts[0].locator,
		data: { text: 'Edited inserted text', color: '#112233', size: 0.02 }
	});
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await expect(entry(page, 31)).toContainText('Edited inserted text');
});

for (const [kind, number] of [['drawing', 32], ['image', 33]] as const) {
	test(`row Edit selects the ${kind} on its page for keyboard movement`, async ({ page }) => {
		const state = await setup(page);
		await entry(page, number).locator('[data-rp7-edit]').click();
		await expect(detail(page)).toHaveCount(0);
		const frame = page.getByRole('group', { name: 'Selected annotation', exact: true });
		await expect(frame).toBeVisible();
		await expect(frame).toBeFocused();
		await frame.press('ArrowRight');
		await expect.poll(() => state.pushes.find((row) =>
			row.entity === 'page_annotations' && row.id === id(number) && row.op === 'upsert'
		)?.data.locator).toMatchObject({
			page: 2, rect: { y: number === 33 ? 0.4 : rect.y, width: rect.width, height: rect.height }
		});
		const mutation = state.pushes.find((row) => row.entity === 'page_annotations' && row.id === id(number));
		expect((mutation?.data.locator as { rect: { x: number } }).rect.x).toBeCloseTo(0.105);
	});
}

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
	// Both parts collapse into the comment that owns them, labelled by the page of its note's part.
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
	await expect.poll(() => state.pushes.some((push) => push.entity === 'notes' && push.id === id(43) && push.op === 'delete')).toBe(true);
	await panel(page).getByRole('button', { name: 'Undo', exact: true }).click();
	await expect(row.locator('.rp7-comment')).toHaveText('Spanning comment');
});

test('dialog shows full text and renders sanitized note markdown, traps focus, edits and restores focus', async ({ page }) => {
	const state = await setup(page);
	await expand(page, 1).click();
	const dialog = detail(page);
	await expect(dialog).toBeVisible();
	await expect(dialog.getByRole('heading', { name: 'Comment · p. 1' })).toBeVisible();
	await expect(dialog.locator('blockquote')).toHaveText(fullText);
	await expect(dialog.getByText('Note Color', { exact: true })).toBeVisible();
	await expect(dialog.getByText('Yellow', { exact: true })).toBeVisible();
	const cards = dialog.locator('[data-note-id]');
	await expect(cards).toHaveCount(2);
	// Note bodies render as sanitized markdown: formatting is real, tags and images never survive.
	await expect(cards.first().locator('.reader-markdown strong')).toHaveText(['comment']);
	await expect(cards.first()).toContainText('Original comment');
	expect(await cards.first().innerText()).not.toContain('**');
	await expect(cards.first().locator('img')).toHaveCount(0);
	await expect(cards.nth(1)).toContainText('Second comment');
	expect(await page.evaluate(() => (window as Window & { __unsafe?: number }).__unsafe)).toBeUndefined();
	await expect(dialog.getByRole('button', { name: 'Close annotation details' })).toBeFocused();
	await page.keyboard.press('Shift+Tab');
	await expect(dialog.getByRole('button', { name: /^Delete / })).toBeFocused();
	await page.keyboard.press('Tab');
	await expect(dialog.getByRole('button', { name: 'Close annotation details' })).toBeFocused();

	await dialog.locator(`[data-note-id="${id(11)}"]`).getByRole('button', { name: 'Edit note' }).click();
	await dialog.getByRole('textbox').fill('Edited **中文** comment');
	await dialog.getByRole('button', { name: 'Save note' }).click();
	await expect(cards.first().locator('.reader-markdown strong')).toHaveText(['中文']);
	await expect(cards.first()).toContainText('Edited 中文 comment');
	expect(await cards.first().innerText()).not.toContain('**');
	await expect(entry(page, 1).locator('.rp7-comment')).toHaveText('Edited 中文 comment');
	await expect.poll(() => state.pushes.some((row) => row.entity === 'notes' && row.data.body_md === 'Edited **中文** comment')).toBe(true);
	// Saving keeps the editor open under its saved name, and the note now owns a delete action.
	const editor = dialog.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(editor.getByRole('textbox')).toHaveValue('Edited **中文** comment');
	await expect(editor.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(dialog).toHaveCount(0);
	await expect(expand(page, 1)).toBeFocused();

	await expand(page, 2).click();
	await detail(page).getByRole('button', { name: 'Add comment' }).click();
	await detail(page).getByRole('textbox').fill('New **comment**');
	await detail(page).getByRole('button', { name: 'Save note' }).click();
	await expect(entry(page, 2).locator('.rp7-comment')).toHaveText('New comment');
	// The footer still closes the whole detail dialog while the saved editor is open.
	await expect(detail(page).getByRole('dialog', { name: 'Edit comment', exact: true })).toBeVisible();
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await expect(expand(page, 2)).toBeFocused();
});

test('the detail card renders underline and strikethrough through the real sanitizer', async ({ page }) => {
	// The unit test mocks DOMPurify, so this proves the formatted output survives the real one.
	const body = '<u>under</u> ~~gone~~ <img src=x onerror="window.__noteUnsafe=1"><script>window.__noteUnsafe=1</script>';
	await setup(page, { notes: [{ ...initialNotes[0], body_md: body }] });
	await expand(page, 1).click();
	const card = detail(page).locator('.reader-markdown');
	await expect(card.locator('u')).toHaveText('under');
	await expect(card.locator('s, del')).toHaveText('gone');
	await expect(card.locator('img, script')).toHaveCount(0);
	expect(await card.innerText()).not.toContain('~~');
	expect(await page.evaluate(() => (window as Window & { __noteUnsafe?: number }).__noteUnsafe)).toBeUndefined();
});

test('closing the dialog auto-saves a typed comment instead of asking to discard it', async ({ page }) => {
	const state = await setup(page);
	await expand(page, 1).click();
	await detail(page).getByRole('button', { name: 'Add comment' }).click();
	await detail(page).getByRole('textbox').fill('Unfinished comment');
	await page.keyboard.press('Escape');
	await expect(detail(page)).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	await expect(expand(page, 1)).toBeFocused();
	// The row excerpt is the oldest comment of the group, so the saved note is anchored by its own id.
	const saved = () => state.pushes.find((row) =>
		row.entity === 'notes' && row.data.highlight_id === id(1) && row.data.body_md === 'Unfinished comment');
	await expect.poll(() => saved()?.id).toBeTruthy();
	await expand(page, 1).click();
	await expect(detail(page).locator(`[data-note-id="${saved()?.id}"]`)).toContainText('Unfinished comment');
});

test('closing a never-saved blank comment keeps the highlight that already existed', async ({ page }) => {
	const state = await setup(page);
	await expand(page, 2).click();
	await detail(page).getByRole('button', { name: 'Add comment' }).click();
	await page.keyboard.press('Escape');
	await expect(detail(page)).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	// The dialog only edits entries that already exist, so a blank draft closes without touching the
	// strikeout. Only the surface Comment action, which creates the anchor itself, drops its own mark.
	await page.waitForTimeout(300);
	await expect(entry(page, 2)).toHaveAttribute('data-panel-kind', 'mark');
	await expect(panel(page).locator('.rp7-content > .rp7-list > [data-panel-entry]')).toHaveCount(6);
	expect(state.pushes).toEqual([]);
});

test('clearing a saved note to blank keeps the comment and its stored body', async ({ page }) => {
	const state = await setup(page);
	await expand(page, 1).click();
	const dialog = detail(page);
	const card = dialog.locator(`[data-note-id="${id(11)}"]`);
	await expect(card).toContainText('Original comment');
	await card.getByRole('button', { name: 'Edit note', exact: true }).click();
	const editor = dialog.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(editor.getByRole('textbox')).toHaveValue(initialNotes[0].body_md);
	await editor.getByRole('textbox').fill('   ');
	await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(editor).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	// A saved note cleared to blank is a revert: the entry, the highlight and the body all stay.
	await expect(dialog).toBeVisible();
	await expect(dialog.locator('[data-note-id]')).toHaveCount(2);
	await expect(card).toContainText('Original comment');
	await page.waitForTimeout(300);
	expect(state.pushes).toEqual([]);
	await expect(entry(page, 1)).toHaveAttribute('data-panel-kind', 'comment');
	await expect(entry(page, 1).locator('.rp7-comment')).toHaveText('Original comment');
	// Reopening the editor shows the stored body, not the blank that was typed over it.
	await card.getByRole('button', { name: 'Edit note', exact: true }).click();
	await expect(dialog.getByRole('dialog', { name: 'Edit comment', exact: true }).getByRole('textbox')).toHaveValue(initialNotes[0].body_md);
});

test('cancelling a comment delete keeps the annotation and its note', async ({ page }) => {
	const state = await setup(page);
	await page.removeLocatorHandler(page.locator('#app-confirmation'));
	// A mark with one comment: deleting it would take the highlight too, so cancelling keeps both.
	await expand(page, 4).click();
	await detail(page).getByRole('button', { name: 'Add comment' }).click();
	await detail(page).getByRole('textbox').fill('Keep **me**');
	await detail(page).getByRole('button', { name: 'Save note' }).click();
	await expect(entry(page, 4)).toHaveAttribute('data-panel-kind', 'comment');
	// The saved editor stays open; cancelling it returns to the comment cards.
	await expect(detail(page).getByRole('dialog', { name: 'Edit comment', exact: true })).toBeVisible();
	await detail(page).getByRole('button', { name: 'Cancel', exact: true }).click();
	await confirmInApp(page, () => detail(page).locator('[data-note-id]').getByRole('button', { name: 'Delete', exact: true }).click(), false, (message) => {
		expect(message).toBe('Delete this comment and its highlight?');
	});
	await expect(entry(page, 4).locator('.rp7-comment')).toHaveText('Keep me');
	await expect(detail(page).locator('[data-note-id]')).toHaveCount(1);

	// With a second comment the delete is a plain note delete, whose cancel leaves both rows alone.
	await detail(page).getByRole('button', { name: 'Add comment' }).click();
	await detail(page).getByRole('textbox').fill('Second **comment**');
	await detail(page).getByRole('button', { name: 'Save note' }).click();
	await expect(detail(page).locator('[data-note-id]')).toHaveCount(2);
	await detail(page).getByRole('button', { name: 'Cancel', exact: true }).click();
	await confirmInApp(page, () => detail(page).locator('[data-note-id]').first().getByRole('button', { name: 'Delete', exact: true }).click(), false, (message) => {
		expect(message).toBe('Delete this note?');
	});
	await expect(entry(page, 4).locator('.rp7-comment')).toHaveText('Keep me');
	await expect(detail(page).locator('[data-note-id]')).toHaveCount(2);
	expect(state.pushes.some((row) => row.op === 'delete')).toBe(false);
});

test('dialog previews text, ink and image, and retries an unavailable image', async ({ page }) => {
	const state = await setup(page, { failImage: true });
	await expand(page, 31).click();
	await expect(detail(page).locator('.rp7-full-text')).toHaveText('Inserted 中文 text\nSecond line');
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await expand(page, 32).click();
	await expect(detail(page).getByRole('img', { name: 'Drawing' })).toHaveAttribute('viewBox', '0.1 0.2 0.4 0.05');
	await expect(detail(page).locator('svg.rp7-ink-preview path')).toHaveCount(2);
	await expect(detail(page).locator('svg.rp7-ink-preview path').first()).toHaveAttribute('stroke', '#112233');
	await expect(detail(page).locator('svg.rp7-ink-preview path').first()).toHaveAttribute('stroke-width', '0.01');
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await page.context().setOffline(true);
	await expand(page, 33).click();
	await expect(detail(page).getByRole('alert')).toContainText('Image unavailable');
	state.failImage = false;
	await page.context().setOffline(false);
	await detail(page).getByRole('button', { name: 'Retry image' }).click();
	await expect(detail(page).getByRole('img', { name: 'Annotation image' })).toBeVisible();
	expect(await detail(page).getByRole('img', { name: 'Annotation image' }).evaluate((img: HTMLImageElement) => img.naturalWidth)).toBe(10);
});

test('dialog delete is two-step; jumping closes the dialog and collapses an overlay', async ({ page }) => {
	const state = await setup(page, { width: 800 });
	await expand(page, 31).click();
	const remove = detail(page).locator('[data-rp7-delete]');
	await remove.click();
	await expect(remove).toHaveText('Delete?');
	await expect(detail(page)).toBeVisible();
	await remove.click();
	await expect(detail(page)).toHaveCount(0);
	await expect(entry(page, 31)).toHaveCount(0);
	await expect.poll(() => state.pushes.some((row) => row.entity === 'page_annotations' && row.id === id(31) && row.op === 'delete')).toBe(true);

	await expand(page, 2).click();
	await detail(page).getByRole('button', { name: 'Go to page' }).click();
	await expect(detail(page)).toHaveCount(0);
	await expect(panel(page)).toHaveCount(0);
	await expect(page.getByRole('textbox', { name: 'Page 2 of 2', exact: true })).toHaveValue('2');
	await expect(page.locator(`[data-panel-flash="${id(2)}"]`)).toBeVisible();
	await expect(page.locator('[data-panel-flash]')).toHaveCount(0, { timeout: 3000 });
});

test('a failed delete keeps the dialog open, restores the entry, and reports the error inside the dialog', async ({ page }) => {
	await setup(page);
	await expand(page, 31).click();
	await page.evaluate(() => {
		const add = IDBObjectStore.prototype.add;
		IDBObjectStore.prototype.add = function (value, key) {
			if (this.name === 'outbox') throw new DOMException('Simulated storage failure', 'QuotaExceededError');
			return key === undefined ? add.call(this, value) : add.call(this, value, key);
		};
	});
	const remove = detail(page).locator('[data-rp7-delete]');
	await remove.click();
	await remove.click();
	await expect(detail(page)).toBeVisible();
	await expect(detail(page).getByRole('alert')).toContainText('A change could not be saved.');
	await expect(remove).toBeEnabled();
	await detail(page).getByRole('button', { name: 'Close annotation details' }).click();
	await expect(entry(page, 31)).toBeVisible();
});

test('opening a comment marker opens only the inline popover and focuses its textbox', async ({ page }) => {
	await setup(page);
	await panel(page).getByRole('searchbox').fill('not present');
	await expect(entry(page, 1)).toHaveCount(0);
	await page.locator(`.pv-mark-comment[data-annotation-id="${id(1)}"]`).click();
	const popover = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(popover).toBeVisible();
	await expect(popover.getByRole('textbox')).toBeFocused();
	await expect(popover.getByRole('textbox')).toHaveValue(initialNotes[0].body_md);
	// The marker click belongs to the popover alone: the sidebar must not reveal the entry behind the filter.
	await expect(panel(page).getByRole('searchbox')).toHaveValue('not present');
	await expect(entry(page, 1)).toHaveCount(0);
	// A second dialog would mean the sidebar detail card opened for the same marker as well.
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true })).toHaveCount(1);
});

test('note and insert targets clear a hiding search and reveal their entries, including other files', async ({ page }) => {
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
	const cases = [
		{ kind: 'note', id: id(11), target: 1, selector: '[data-panel-jump]' },
		{ kind: 'insert', id: id(31), target: 31, selector: '[data-panel-jump]' },
		{ kind: 'insert', id: id(34), target: 34, selector: '[data-rp7-expand]' }
	];
	for (const item of cases) {
		await panel(page).getByRole('searchbox').fill('hides this entry');
		await page.evaluate((detail) => window.dispatchEvent(new CustomEvent('rp7-reveal', { detail })), item);
		await expect(panel(page).getByRole('searchbox')).toHaveValue('');
		await expect(entry(page, item.target).locator(item.selector)).toBeFocused();
		await expect(entry(page, item.target)).toHaveClass(/rp7-entry-flash/);
	}
	await page.evaluate((id) => window.dispatchEvent(new CustomEvent('rp7-reveal', {
		detail: { kind: 'note', id }
	})), id(12));
	await expect(panel(page).locator(`[data-note-id="${id(12)}"]`)).toHaveCount(0);
});

test('a reduced-motion page jump uses a static outline and collapses the overlay', async ({ page }) => {
	await page.emulateMedia({ reducedMotion: 'reduce' });
	await setup(page, { width: 800 });
	await entry(page, 31).locator('[data-panel-jump]').click();
	await expect(panel(page)).toHaveCount(0);
	const flash = page.locator(`[data-panel-flash="${id(31)}"]`);
	await expect(flash).toBeVisible();
	await expect(flash).toHaveCSS('animation-name', 'none');
	await expect(flash).toHaveCSS('outline-style', 'solid');
	await expect(flash).toHaveCount(0, { timeout: 3000 });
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
	await lastVisible.locator('[data-rp7-expand]').focus();
	await page.keyboard.press('Tab');
	await expect.poll(() => page.evaluate(() => document.activeElement?.closest('[data-panel-entry]')?.getAttribute('data-panel-entry'))).not.toBe(lastId);
	await scroller.evaluate((element) => { element.scrollTop = element.scrollHeight; });
	await expect(entry(page, 1599)).toBeVisible();
	expect(await rows.count()).toBeLessThanOrEqual(80);
});

test('both current-file and other-file lists stay bounded when there are 600 results', async ({ page }) => {
	await setup(page, { large: true, splitOther: true });
	await expect(panel(page).getByText('300 annotations')).toBeVisible();
	const rows = panel(page).locator('[data-panel-entry]');
	expect(await rows.count()).toBeLessThanOrEqual(80);
	await panel(page).getByText('Other Files (300)').click();
	const scroller = panel(page).locator('.rp7-content');
	await scroller.evaluate((element) => { element.scrollTop = element.scrollHeight; });
	await expect(entry(page, 1599)).toBeVisible();
	expect(await rows.count()).toBeLessThanOrEqual(80);
	await expect(entry(page, 1599).locator('[data-panel-jump]')).toBeDisabled();
});

test('annotations pane no longer offers standalone book notes', async ({ page }) => {
	await setup(page);
	await expect(panel(page).getByRole('region', { name: 'Book notes' })).toHaveCount(0);
	await expect(panel(page).getByRole('button', { name: 'Add book note' })).toHaveCount(0);
	await expect(panel(page).getByRole('button', { name: 'Add comment', exact: true })).toHaveCount(0);
});

for (const theme of ['light', 'dark']) {
	test(`sidebar and dialog are axe clean in ${theme} mode`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await setup(page);
		expect((await new AxeBuilder({ page }).include('.pv-sidebar').analyze()).violations).toEqual([]);
		await expand(page, 1).click();
		expect((await new AxeBuilder({ page }).include('dialog.rp7-dialog').analyze()).violations).toEqual([]);
	});
}
