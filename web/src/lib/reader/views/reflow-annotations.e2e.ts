import { confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import { expect, test, type Frame, type Page } from '@playwright/test';
import { azw3Fixture, cbzFixture, epubFixture, fb2Fixture, fbzFixture, mobiFixture } from '../fixtures';

test.use({ serviceWorkers: 'block' });

const passage = 'A passage worth highlighting.';
const timestamp = '2026-11-03T00:00:00Z';
type Row = Record<string, unknown>;
type Mutation = {
	entity: string;
	id?: string;
	op: string;
	data: Row;
	updated_at: number;
};

async function setup(page: Page, format = 'epub', bytes = epubFixture()) {
	const file = {
		id: 31, format, size_bytes: bytes.length,
		download_url: `/api/v1/books/21/files/31?v=${'a'.repeat(64)}`
	};
	const book = {
		id: 21, library_id: 1, title: 'Reflow marks fixture', sort_title: 'Reflow marks fixture',
		subtitle: null, description: null, language: 'en', publisher: null, published_date: null,
		page_count: null, cover_url: null, cover_source: null, authors: [], series: null, tags: [],
		identifiers: [], files: [file], field_sources: [], created_at: timestamp, updated_at: timestamp
	};
	const state = {
		rev: 1,
		mutations: [] as Mutation[],
		highlights: [] as Row[],
		bookmarks: [] as Row[]
	};
	await page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		if (path === '/api/v1/setup') return route.fulfill({ json: { required: false } });
		if (path === '/api/v1/auth/me') {
			return route.fulfill({ json: {
				user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' }
			} });
		}
		if (path === '/api/v1/books/21') return route.fulfill({ json: { book } });
		if (path === '/api/v1/books/21/files/31') {
			return route.fulfill({ contentType: 'application/octet-stream', body: bytes });
		}
		if (path === '/api/v1/me/books/21') {
			return route.fulfill({ json: {
				user_book: null, progress: null, highlights: state.highlights,
				bookmarks: state.bookmarks
			} });
		}
		if (path === '/api/v1/me/settings') {
			return route.fulfill({ json: { settings: [
				{ key: `reader.${format}`, value: { font: 'serif' }, updated_at: timestamp, rev: 1 }
			] } });
		}
		if (path === '/api/v1/sync/pull') {
			const cursor = Number(new URL(route.request().url()).searchParams.get('cursor'));
			const newer = (row: Row) => Number(row.rev) > cursor;
			return route.fulfill({ json: {
				cursor: state.rev, user_books: [], reading_progress: [], user_settings: [],
				highlights: state.highlights.filter(newer),
				bookmarks: state.bookmarks.filter(newer)
			} });
		}
		if (path === '/api/v1/sync/push') {
			const { mutations } = route.request().postDataJSON() as { mutations: Mutation[] };
			for (const mutation of mutations) {
				state.rev += 1;
				state.mutations.push(mutation);
				if (mutation.entity !== 'highlights' && mutation.entity !== 'bookmarks') continue;
				const rows = state[mutation.entity];
				const previous = rows.find((row) => row.id === mutation.id);
				const remaining = rows.filter((row) => row.id !== mutation.id);
				if (mutation.op === 'upsert') {
					remaining.push({
						...previous, ...mutation.data, id: mutation.id,
						created_at: previous?.created_at ?? new Date(mutation.updated_at).toISOString(),
						updated_at: new Date(mutation.updated_at).toISOString(), deleted_at: null, rev: state.rev
					});
				}
				state[mutation.entity] = remaining;
			}
			return route.fulfill({ json: {
				results: mutations.map((_, index) => ({ index, status: 'applied' }))
			} });
		}
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	await page.goto('/read/21/31');
	await expect(page.getByRole('button', { name: 'Next page', exact: true })).toBeEnabled();
	return state;
}

async function bookFrame(page: Page, text = passage): Promise<Frame> {
	let frame: Frame | undefined;
	await expect(async () => {
		frame = undefined;
		for (const candidate of page.frames().filter((item) => item.url().startsWith('blob:'))) {
			if (await candidate.getByText(text, { exact: true }).isVisible()) {
				frame = candidate;
				break;
			}
		}
		expect(frame).toBeDefined();
	}).toPass({ timeout: 10_000 });
	if (!frame) throw new Error('The Foliate text frame did not load.');
	return frame;
}

async function selectPassage(page: Page, text = passage) {
	const frame = await bookFrame(page);
	await frame.getByText(passage, { exact: true }).evaluate((element, selectedText) => {
		window.focus();
		const range = document.createRange();
		const walker = document.createTreeWalker(element, NodeFilter.SHOW_TEXT);
		let node: Node | null;
		while ((node = walker.nextNode())) {
			const offset = node.textContent?.indexOf(selectedText) ?? -1;
			if (offset < 0) continue;
			range.setStart(node, offset);
			range.setEnd(node, offset + selectedText.length);
			break;
		}
		if (!node) throw new Error(`Missing selection text: ${selectedText}`);
		const selection = document.getSelection()!;
		selection.removeAllRanges();
		selection.addRange(range);
		document.dispatchEvent(new Event('selectionchange'));
	}, text);
	await expect(selectionToolbar(page)).toBeVisible();
	return frame;
}

const selectionToolbar = (page: Page) => page.getByRole('toolbar', { name: 'Selection actions', exact: true });
/** A style button lands the ink immediately; the popover then recolours that same row. */
async function pickColour(page: Page, style: 'highlight' | 'underline', colour: string) {
	const toolbar = selectionToolbar(page);
	const popover = toolbar.locator('.pv8-palette-popover');
	await toolbar.locator(`[data-mark-style="${style}"]`).click();
	await expect(popover).toBeVisible();
	await popover.locator(`[data-color="${colour}"]`).click();
	await expect(popover).toHaveCount(0);
}
const highlights = (state: Awaited<ReturnType<typeof setup>>) =>
	state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'upsert');

for (const width of [1440, 375]) {
	test(`EPUB header bookmarks use selected text and support row navigation, edit and delete at ${width}px`, async ({ page }) => {
		await page.setViewportSize({ width, height: 800 });
		const state = await setup(page);
		const toggle = page.getByTestId('reflow-bookmark-toggle');
		await expect(toggle).toBeVisible();
		await expect(toggle).toHaveAttribute('aria-pressed', 'false');
		await selectPassage(page);
		await toggle.click();
		await expect(toggle).toHaveAttribute('aria-pressed', 'true');
		await expect.poll(() => state.bookmarks.length).toBe(1);
		expect(state.bookmarks[0]).toMatchObject({ label: passage });
		await page.getByRole('tab', { name: 'Contents', exact: true }).click();
		await page.getByRole('tabpanel', { name: 'Contents', exact: true })
			.getByRole('button', { name: 'Second', exact: true }).click();
		await bookFrame(page, 'Second section');
		await expect(toggle).toHaveAttribute('aria-pressed', 'false');
		await page.getByRole('tab', { name: 'Bookmarks', exact: true }).click();
		const bookmarks = page.getByRole('tabpanel', { name: 'Bookmarks', exact: true });
		const row = bookmarks.locator('[data-bookmark-id]');
		await expect(row.locator('[data-bookmark-label]')).toHaveText(passage);
		await expect(row.getByRole('button', { name: 'Jump', exact: true })).toHaveCount(0);
		await row.getByRole('button', { name: 'Edit', exact: true }).click();
		await bookFrame(page, 'Second section');
		const label = 'A deliberately long bookmark label for checking compact one-line ellipsis rendering '.repeat(2);
		await bookmarks.getByRole('textbox', { name: /^Label/ }).fill(label);
		await bookmarks.getByRole('button', { name: 'Save', exact: true }).click();
		const labelElement = row.locator('[data-bookmark-label]');
		await expect(labelElement).toHaveText(label);
		await expect(labelElement).toHaveCSS('white-space', 'nowrap');
		await expect(labelElement).toHaveCSS('text-overflow', 'ellipsis');
		expect(await labelElement.evaluate((element) => element.scrollWidth > element.clientWidth)).toBe(true);
		await row.locator('[data-bookmark-jump]').click();
		await bookFrame(page);
		await expect(toggle).toHaveAttribute('aria-pressed', 'true');
		if (width < 1024) {
			await expect(bookmarks).toHaveCount(0);
			await page.getByRole('tab', { name: 'Bookmarks', exact: true }).click();
		}
		await confirmInApp(page, () => row.getByRole('button', { name: 'Delete', exact: true }).click());
		await expect(row).toHaveCount(0);
		await expect(toggle).toHaveAttribute('aria-pressed', 'false');
		await expect.poll(() => state.bookmarks.length).toBe(0);
		await toggle.click();
		await expect(toggle).toHaveAttribute('aria-pressed', 'true');
		await toggle.click();
		await expect(toggle).toHaveAttribute('aria-pressed', 'false');
		await expect.poll(() => state.bookmarks.length).toBe(0);
	});
}

async function openAnnotations(page: Page) {
	const tab = page.getByRole('tab', { name: 'Annotations', exact: true });
	if (await tab.getAttribute('aria-selected') !== 'true') await tab.click();
	await expect(page.getByRole('tabpanel', { name: 'Annotations', exact: true })).toBeVisible();
}

async function expectNoAnnotationCreationControls(page: Page) {
	const panel = page.getByRole('tabpanel', { name: 'Annotations', exact: true });
	await expect(panel.getByRole('button', { name: /^(Add book note|Highlight selection|Highlight current page)$/ })).toHaveCount(0);
	await expect(panel.getByText('Selected Text', { exact: true })).toHaveCount(0);
	await expect(panel.getByRole('combobox')).toHaveCount(0);
}

for (const width of [1280, 360]) {
	test(`EPUB annotation pane only lists annotations while selection toolbar creates them at ${width}px`, async ({ page }) => {
		await page.setViewportSize({ width, height: 900 });
		const state = await setup(page);
		await openAnnotations(page);
		await expectNoAnnotationCreationControls(page);
		await expect(page.getByText('No annotations yet. Select text to highlight, or use Insert.', { exact: true })).toBeVisible();
		await selectPassage(page);
		await expectNoAnnotationCreationControls(page);
		await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
		await expect.poll(() => state.highlights.length).toBe(1);
		await openAnnotations(page);
		await expect(page.locator('.rp7-excerpt')).toHaveText(passage);
		await expectNoAnnotationCreationControls(page);
	});
}

for (const viewport of [{ width: 1280, height: 900 }, { width: 360, height: 740 }]) {
	test(`EPUB mouse selection opens the shared toolbar inside the reader at ${viewport.width}px`, async ({ page }) => {
		await page.setViewportSize(viewport);
		await setup(page);
		const frame = await bookFrame(page);
		const iframe = await frame.frameElement();
		const frameBox = await iframe.boundingBox();
		if (!frameBox) throw new Error('The Foliate iframe has no bounds.');
		const frameSize = await iframe.evaluate((element) => {
			if (!(element instanceof HTMLIFrameElement)) throw new Error('The Foliate frame is not an iframe.');
			return {
				width: element.offsetWidth, height: element.offsetHeight,
				left: element.clientLeft, top: element.clientTop
			};
		});
		const scaleX = frameBox.width / frameSize.width;
		const scaleY = frameBox.height / frameSize.height;
		const rects = await frame.getByText(passage, { exact: true }).evaluate((element) => {
			const range = document.createRange();
			range.selectNodeContents(element);
			return [...range.getClientRects()].filter((rect) => rect.width > 0).map((rect) => ({
				x: rect.x, y: rect.y, width: rect.width, height: rect.height
			}));
		});
		expect(rects.length).toBeGreaterThan(0);
		const first = rects[0];
		const last = rects.at(-1)!;
		await page.mouse.move(frameBox.x + (frameSize.left + first.x + 1) * scaleX,
			frameBox.y + (frameSize.top + first.y + first.height / 2) * scaleY);
		await page.mouse.down();
		await page.mouse.move(frameBox.x + (frameSize.left + last.x + last.width - 1) * scaleX,
			frameBox.y + (frameSize.top + last.y + last.height / 2) * scaleY, { steps: 12 });
		await page.mouse.up();
		await expect.poll(() => frame.evaluate(() => document.getSelection()?.toString().trim())).toContain('passage worth');

		const toolbar = selectionToolbar(page);
		await expect(toolbar).toBeVisible();
		await expect(toolbar).toHaveAttribute('data-testid', 'pv8-selection-toolbar');
		for (const style of ['highlight', 'underline', 'strikeout']) {
			await expect(toolbar.locator(`[data-mark-style="${style}"]`)).toBeVisible();
		}
		for (const name of ['Copy', 'Comment', 'Bookmark']) {
			await expect(toolbar.getByRole('button', { name, exact: true })).toBeVisible();
		}
		await expect(async () => {
			const bar = await toolbar.boundingBox();
			const surface = await page.locator('#reader-surface').boundingBox();
			if (!bar || !surface) throw new Error('Missing reader or toolbar bounds.');
			// Narrow viewports dock the toolbar to the bottom edge, so allow the page gutter.
			const docked = bar.y + bar.height >= viewport.height - 16;
			expect(bar.x).toBeGreaterThanOrEqual(docked ? 0 : surface.x);
			expect(bar.y).toBeGreaterThanOrEqual(docked ? 0 : surface.y);
			// Docked toolbars hug the viewport edges instead of the surface.
			expect(bar.x + bar.width).toBeLessThanOrEqual(docked ? viewport.width : Math.min(surface.x + surface.width, viewport.width));
			expect(bar.y + bar.height).toBeLessThanOrEqual(docked ? viewport.height : Math.min(surface.y + surface.height, viewport.height));
		}).toPass();
	});
}

test('EPUB toolbar saves three CFI mark styles and remembers independent palette colors', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	// The style button lands the highlight, then the swatch recolours that same row.
	await pickColour(page, 'highlight', 'blue');
	await expect.poll(() => highlights(state).length).toBe(2);
	expect(highlights(state).at(-1)?.data).toMatchObject({
		book_id: 21, book_file_id: 31, text: passage, color: 'blue', style: 'highlight',
		locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
	});
	const locator = highlights(state).at(-1)!.data.locator;
	// The palette stays on the text so the ink can be changed right away.
	await expect(selectionToolbar(page)).toBeVisible();
	await page.keyboard.press('Escape');

	await selectPassage(page, 'worth');
	await pickColour(page, 'underline', 'cyan');
	await expect.poll(() => highlights(state).at(-1)?.data).toMatchObject({
		// The unified palette stores the preset name; its saturated hex is only the painted ink.
		text: 'worth', color: 'cyan', style: 'underline',
		locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
	});
	expect(highlights(state).at(-1)?.data.locator).not.toEqual(locator);
	await page.keyboard.press('Escape');

	await selectPassage(page, 'highlighting.');
	await selectionToolbar(page).locator('[data-mark-style="strikeout"]').click();
	await expect.poll(() => highlights(state).at(-1)?.data.style).toBe('strikeout');
	expect(highlights(state).at(-1)?.data).toMatchObject({
		// A strikeout is always fixed black and opens no colour panel.
		text: 'highlighting.', color: '#000000', style: 'strikeout',
		locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
	});
	expect(highlights(state).at(-1)?.data.locator).not.toEqual(locator);
	await page.keyboard.press('Escape');
	await expect(selectionToolbar(page)).toHaveCount(0);
	expect(highlights(state)).toHaveLength(5);
	await expect.poll(() => state.highlights.length).toBe(3);
	await page.reload();
	const restoredFrame = await bookFrame(page);
	const iframe = await restoredFrame.frameElement();
	for (const [style, text, color] of [
		['highlight', passage, '#60a5fa'], ['underline', 'worth', '#22d3ee'],
		['strikeout', 'highlighting.', '#000000']
	] as const) {
		// Foliate keeps the SVG beside its iframe inside a closed shadow root.
		const paintedStyle = () => iframe.evaluate((element, { style, text }) => {
			const doc = (element as HTMLIFrameElement).contentDocument!;
			const paragraph = doc.querySelector('#passage')!;
			const node = paragraph.firstChild!;
			const start = node.textContent!.indexOf(text);
			const range = doc.createRange();
			range.setStart(node, start);
			range.setEnd(node, start + text.length);
			return {
				expected: [...range.getClientRects()].map(({ x, y, width, height }) => ({ x, y, width, height })),
				groups: [...element.parentElement!.querySelectorAll(`svg [data-annotation-style="${style}"]`)].map((group) => ({
					color: group.getAttribute('fill'),
					rects: [...group.querySelectorAll('rect')].map((rect) => ({
						x: Number(rect.getAttribute('x')), y: Number(rect.getAttribute('y')),
						width: Number(rect.getAttribute('width')), height: Number(rect.getAttribute('height'))
					}))
				}))
			};
		}, { style, text });
		await expect.poll(async () => (await paintedStyle()).groups.length).toBe(1);
		const { groups, expected } = await paintedStyle();
		expect(groups[0].color).toBe(color);
		expect(expected.length).toBeGreaterThan(0);
		expect(groups[0].rects).toHaveLength(expected.length);
		for (const [index, rect] of groups[0].rects.entries()) {
			const source = expected[index];
			expect(rect.width).toBeGreaterThan(0);
			expect(rect.x).toBeCloseTo(source.x, 1);
			expect(rect.width).toBeCloseTo(source.width, 1);
			expect(rect.height).toBeCloseTo(style === 'highlight' ? source.height : 2, 1);
			const y = style === 'highlight' ? source.y
				: style === 'underline' ? source.y + source.height - 1 : source.y + source.height / 2;
			expect(rect.y).toBeCloseTo(y, 1);
		}
	}
	// The toolbar has no colour dots any more: the palettes carry the remembered ink instead.
	expect(await page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('blue');
	expect(await page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.line'))).toBe('cyan');
	await openAnnotations(page);
	await expect(page.locator('.rp7-excerpt')).toHaveText([passage, 'worth', 'highlighting.']);
});

test('EPUB expands a re-highlighted range in place instead of adding a row', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page, 'worth');
	await pickColour(page, 'highlight', 'red');
	await expect.poll(() => state.highlights.length).toBe(1);
	const first = state.highlights[0].id;
	await page.keyboard.press('Escape');
	// The larger selection covers the red mark, so the existing row takes the new range and colour.
	await selectPassage(page);
	await pickColour(page, 'highlight', 'blue');
	await expect.poll(() => state.highlights[0]?.color).toBe('blue');
	expect(state.highlights.length).toBe(1);
	expect(state.highlights[0]).toMatchObject({ id: first, color: 'blue', text: passage });
});

test('EPUB keeps a highlight and an underline on the same range', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="underline"]').click();
	await expect.poll(() => state.highlights.length).toBe(2);
	const frame = await bookFrame(page);
	// Foliate keeps the SVG beside its iframe inside a closed shadow root.
	const painted = (style: string) => frame.frameElement().then((iframe) => iframe.evaluate((element, value) => {
		const groups = element.parentElement!.querySelectorAll(`svg [data-annotation-style="${value}"]`);
		return groups.length;
	}, style));
	await expect.poll(() => painted('highlight')).toBe(1);
	await expect.poll(() => painted('underline')).toBe(1);
});

test('EPUB annotation pane reflects toolbar comments, row jumps and deletions', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const sticky = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await expect(sticky).toBeVisible();
	await expect(sticky.locator('textarea')).toBeFocused();
	await expect(page.getByRole('textbox', { name: 'Note in Markdown' })).toHaveCount(0);
	for (const name of ['Bold', 'Italic', 'Underline', 'Strikethrough', 'Bullet List']) {
		await expect(sticky.getByRole('button', { name, exact: true })).toBeVisible();
	}
	await expect(sticky.getByRole('button', { name: 'Save note', exact: true })).toBeVisible();
	await sticky.locator('textarea').fill('A **linked** EPUB comment');
	await sticky.getByRole('button', { name: 'Save note', exact: true }).click();
	// One annotation: the comment body rides on the highlight row that carries the mark.
	await expect.poll(() => state.highlights[0]).toMatchObject({ text: passage, body_md: 'A **linked** EPUB comment', locator: { type: 'cfi', value: expect.stringContaining('epubcfi(') } });
	// Saving keeps the editor open on the saved note, which now owns a row and can be deleted.
	const saved = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(saved.locator('textarea')).toHaveValue('A **linked** EPUB comment');
	await expect(saved.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await saved.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await openAnnotations(page);
	await expectNoAnnotationCreationControls(page);
	const row = page.locator('.rp7-entry');
	await expect(row).toHaveCount(1);
	await expect(row.locator('.rp7-comment')).toHaveText('A **linked** EPUB comment');
	await expect(row.locator('strong')).toHaveCount(0);
	// A highlight carrying a comment is one Comment row tinted by its sticky note, not by the mark colour.
	await expect(row.locator('.rp7-swatch')).toHaveClass(/rp7-note-swatch/);
	await expect(row.locator('.rp7-swatch')).toHaveCSS('background-color', 'rgb(255, 243, 175)');
	await expect(row).toHaveCSS('height', '56px');
	// The row is the whole annotation: one jump target and one delete action, with no other-file section.
	await expect(row.locator('[data-panel-jump]')).toHaveCount(1);
	await expect(row.locator('[data-rp7-delete]')).toHaveCount(1);
	await expect(page.getByText('Other Files')).toHaveCount(0);
	// A row jump selects the annotation the reading position follows and keeps a docked sidebar open.
	await row.locator('[data-panel-jump]').click();
	await expect(row).toHaveAttribute('data-panel-selected', '');
	// A search that hides the row keeps the selection; clearing it brings the same row back selected.
	const search = page.getByRole('searchbox', { name: 'Search Annotations', exact: true });
	await search.fill('missing');
	await expect(row).toHaveCount(0);
	await search.fill('');
	await expect(row).toHaveAttribute('data-panel-selected', '');

	// The page note marker still opens the saved note card, which is the only comment editor left.
	const frame = await bookFrame(page);
	const iframe = await frame.frameElement();
	await expect.poll(() => iframe.evaluate((element) =>
		element.parentElement!.querySelectorAll('[data-annotation-note]').length)).toBe(1);
	// A comment paints only its marker: no style group and no text ink underneath.
	expect(await iframe.evaluate((element) =>
		element.parentElement!.querySelectorAll('[data-annotation-style]').length)).toBe(0);
	await iframe.evaluate((element) => {
		element.parentElement!.querySelector('[data-annotation-note]')!
			.dispatchEvent(new MouseEvent('click', { bubbles: true }));
	});
	const editor = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(editor.locator('textarea')).toHaveValue('A **linked** EPUB comment');
	await editor.locator('textarea').fill('Edited **plain** comment');
	await editor.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => state.highlights[0]?.body_md).toBe('Edited **plain** comment');
	// Saving keeps the editor open with the committed body, so closing needs no discard confirm.
	await expect(editor.locator('textarea')).toHaveValue('Edited **plain** comment');
	await expect(editor.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await openAnnotations(page);
	await expect(row.locator('.rp7-comment')).toHaveText('Edited **plain** comment');
	await search.fill('plain');
	await expect(row).toHaveCount(1);
	await search.fill('');

	// A comment row deletes as one unit: its button is the confirmation, so no dialog is expected here.
	await row.locator('[data-rp7-delete]').click();
	// Deleting the last comment removes the annotation instead of leaving a bare highlight behind.
	await expect.poll(() => state.highlights.length).toBe(0);
	await expect(row).toHaveCount(0);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await openAnnotations(page);
	await expect(page.locator('.rp7-excerpt')).toHaveText(passage);
	await expect(page.locator('.rp7-swatch')).toHaveClass(/rp7-fill/);
	await expectNoAnnotationCreationControls(page);
});

test('EPUB keeps an underline and a comment as independent rows and paints only the comment marker', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="underline"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await page.keyboard.press('Escape');
	await page.keyboard.press('Escape');

	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const editor = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await editor.locator('textarea').fill('Underline plus note');
	await editor.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(2);
	const underline = state.highlights.find((row) => row.body_md === '');
	const note = state.highlights.find((row) => row.body_md === 'Underline plus note');
	expect(underline).toMatchObject({ style: 'underline' });
	expect(note).toMatchObject({ color: 'yellow' });
	await page.getByRole('dialog', { name: 'Edit comment', exact: true }).getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);

	// One underline group, no highlight fill, and a single trailing note marker.
	const frame = await bookFrame(page);
	const iframe = await frame.frameElement();
	const paint = () => iframe.evaluate((element) => ({
		underline: element.parentElement!.querySelectorAll('svg [data-annotation-style="underline"]').length,
		highlight: element.parentElement!.querySelectorAll('svg [data-annotation-style="highlight"]').length,
		note: element.parentElement!.querySelectorAll('[data-annotation-note]').length
	}));
	await expect.poll(paint).toEqual({ underline: 1, highlight: 0, note: 1 });

	await openAnnotations(page);
	await expect(page.locator('.rp7-entry')).toHaveCount(2);
	await expect(page.locator('.rp7-excerpt')).toHaveText([passage, passage]);
	const commentRow = page.locator('.rp7-entry').filter({ hasText: 'Underline plus note' });
	await expect(commentRow).toHaveCount(1);
	await commentRow.locator('[data-rp7-delete]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await expect(page.locator('.rp7-entry')).toHaveCount(1);
	await expect(page.locator('.rp7-swatch')).toHaveClass(/rp7-line/);
	// Deleting the comment leaves the underline's ink and removes only its marker.
	await expect.poll(paint).toEqual({ underline: 1, highlight: 0, note: 0 });
});

test('EPUB cancelling an empty toolbar comment removes only its note and preserves existing highlights', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	const original = state.highlights[0].id;
	await page.keyboard.press('Escape');
	// A comment is an independent anchor: it never splits the highlight underneath it.
	await selectPassage(page, 'worth');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(2);
	const note = state.highlights.find((row) => row.id !== original)!;
	expect(note).toMatchObject({ body_md: '' });
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	// An empty brand-new comment saves nothing, so closing it needs no discard confirmation.
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0].id).toBe(original);
	await expect.poll(() => state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete').length).toBe(1);
});

test('EPUB cancelling an empty comment leaves the already marked range untouched', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await pickColour(page, 'highlight', 'red');
	await expect.poll(() => highlights(state).length).toBe(2);
	const mark = state.highlights[0];
	expect(mark).toMatchObject({ color: 'red', style: 'highlight' });
	await page.keyboard.press('Escape');

	// The comment adds its own note row; the red highlight keeps its ink throughout.
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(2);
	expect(state.highlights.find((row) => row.id === mark.id)?.color).toBe('red');
	await page.getByRole('dialog', { name: 'Add comment', exact: true }).getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);

	// Cancelling the empty note deletes only that note; the reader's own highlight is unchanged.
	await expect.poll(() => state.highlights.length).toBe(1);
	await expect.poll(() => state.highlights[0]?.color).toBe('red');
	expect(state.highlights[0]).toMatchObject({ id: mark.id, color: 'red', style: 'highlight', body_md: '' });
	expect(state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete')).toHaveLength(1);
});

test('EPUB closing a comment with typed text auto-saves the note without a discard dialog', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const editor = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await editor.locator('textarea').fill('Saved by closing');
	await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	// The note carries the comment colour key, so its marker and card agree after the auto-save.
	await expect.poll(() => state.highlights[0]).toMatchObject({ body_md: 'Saved by closing', color: 'yellow', style: 'highlight' });
	await openAnnotations(page);
	await expect(page.locator('.rp7-comment')).toHaveText('Saved by closing');
	await expect(page.locator('.rp7-swatch')).toHaveClass(/rp7-note-swatch/);
});

test('EPUB clearing a saved comment to blank restores its body when the card closes', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const creator = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await creator.locator('textarea').fill('Stored EPUB body');
	await creator.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	const saved = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(saved.locator('textarea')).toHaveValue('Stored EPUB body');
	await saved.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);

	// Reopen the saved note from its in-page marker, then blank it.
	const frame = await bookFrame(page);
	const iframe = await frame.frameElement();
	await expect.poll(() => iframe.evaluate((element) =>
		element.parentElement!.querySelectorAll('[data-annotation-note]').length)).toBe(1);
	const openNote = () => iframe.evaluate((element) => {
		element.parentElement!.querySelector('[data-annotation-note]')!
			.dispatchEvent(new MouseEvent('click', { bubbles: true }));
	});
	await openNote();
	const card = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(card.locator('textarea')).toHaveValue('Stored EPUB body');
	// Creating the mark and saving its body are two upserts of the same row; blanking must add none.
	const writes = () => state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'upsert').length;
	const baseline = writes();
	await card.locator('textarea').fill('   ');
	await card.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	await page.waitForTimeout(300);
	// A cleared existing comment writes nothing and deletes nothing, so state keeps the stored body.
	expect(state.mutations.filter((mutation) => mutation.op === 'delete')).toEqual([]);
	expect(writes()).toBe(baseline);
	expect(state.highlights).toHaveLength(1);
	expect(state.highlights[0].body_md).toBe('Stored EPUB body');
	// The reopened card shows the previous body instead of the blank the reader typed.
	await openNote();
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true }).locator('textarea')).toHaveValue('Stored EPUB body');
});

test('EPUB copy preserves selection, native collapse exposes no sidebar creation controls, and Escape dismisses', async ({ page, context }) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const state = await setup(page);
	const frame = await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Copy', exact: true }).click();
	await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(passage);
	await expect.poll(() => frame.evaluate(() => document.getSelection()?.toString())).toBe(passage);
	await expect(selectionToolbar(page)).toBeVisible();
	await frame.evaluate(() => {
		document.getSelection()?.collapseToStart();
	});
	await expect(selectionToolbar(page)).toHaveCount(0);
	await openAnnotations(page);
	await expectNoAnnotationCreationControls(page);
	expect(highlights(state)).toHaveLength(0);
	await selectPassage(page);
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0]).toMatchObject({ text: passage, style: 'highlight' });
	await page.getByRole('tab', { name: 'Annotations', exact: true }).click();

	await selectPassage(page);
	await page.keyboard.press('Escape');
	await expect(selectionToolbar(page)).toHaveCount(0);
	expect(highlights(state)).toHaveLength(1);

	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Bookmark', exact: true }).click();
	await expect.poll(() => state.bookmarks.length).toBe(1);
	expect(state.bookmarks[0]).toMatchObject({
		label: passage, book_file_id: 31,
		locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
	});
	await expect(selectionToolbar(page)).toHaveCount(0);
});

test('EPUB element-boundary selections paint their saved highlight before and after reload', async ({ page }) => {
	const state = await setup(page);
	let frame = await bookFrame(page);
	await frame.getByText(passage, { exact: true }).evaluate((element) => {
		window.focus();
		const range = document.createRange();
		range.selectNodeContents(element);
		const selection = document.getSelection()!;
		selection.removeAllRanges();
		selection.addRange(range);
	});
	await expect(selectionToolbar(page)).toBeVisible();
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0]).toMatchObject({
		text: passage, style: 'highlight', color: 'yellow', locator: { type: 'cfi', value: expect.stringContaining('epubcfi(') }
	});
	for (const reload of [false, true]) {
		if (reload) {
			await page.reload();
			frame = await bookFrame(page);
		}
		const iframe = await frame.frameElement();
		await expect(async () => {
			const { expected, painted } = await iframe.evaluate((element) => {
				const doc = (element as HTMLIFrameElement).contentDocument!;
				const range = doc.createRange();
				range.selectNodeContents(doc.querySelector('#passage')!);
				const rects = (items: Iterable<DOMRect>) =>
					[...items].map(({ x, y, width, height }) => ({ x, y, width, height }));
				return {
					expected: rects(range.getClientRects()),
					painted: [...element.parentElement!.querySelectorAll('svg [data-annotation-style="highlight"]')].map((group) => ({
						color: group.getAttribute('fill'),
						rects: [...group.querySelectorAll('rect')].map((rect) => ({
							x: Number(rect.getAttribute('x')), y: Number(rect.getAttribute('y')),
							width: Number(rect.getAttribute('width')), height: Number(rect.getAttribute('height'))
						}))
					}))
				};
			});
			expect(painted).toHaveLength(1);
			expect(expected.length).toBeGreaterThan(0);
			expect(painted[0].color).toBe('#facc15');
			expect(painted[0].rects).toEqual(expected);
			expect(painted[0].rects.every((rect) => rect.width > 0 && rect.height > 0)).toBe(true);
		}).toPass();
	}
});

for (const [format, fixture] of [
	['mobi', mobiFixture], ['azw3', azw3Fixture], ['fb2', fb2Fixture], ['fbz', fbzFixture]
] as const) {
	test(`${format.toUpperCase()} uses the same toolbar and persists an underline with a CFI locator`, async ({ page }) => {
		const state = await setup(page, format, fixture());
		await selectPassage(page);
		await selectionToolbar(page).locator('[data-mark-style="underline"]').click();
		await expect.poll(() => state.highlights.length).toBe(1);
		expect(state.highlights[0]).toMatchObject({
			text: passage, style: 'underline', color: '#000000',
			locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
		});
		// The toolbar and the line palette stay on the text after the style button lands the ink.
		await expect(selectionToolbar(page)).toBeVisible();
		await expect(selectionToolbar(page).locator('.pv8-palette-popover')).toBeVisible();
		const bookmark = page.getByTestId('reflow-bookmark-toggle');
		await bookmark.click();
		await expect(bookmark).toHaveAttribute('aria-pressed', 'true');
		await expect.poll(() => state.bookmarks.length).toBe(1);
		expect(state.bookmarks[0]).toMatchObject({
			label: 'First section', locator: { type: 'cfi', value: expect.stringContaining('epubcfi(') }
		});
		await page.getByRole('tab', { name: 'Bookmarks', exact: true }).click();
		const row = page.locator('[data-bookmark-id]');
		await expect(row.locator('[data-bookmark-label]')).toHaveText('First section');
		await expect(row.locator('time')).toBeVisible();
		await bookmark.click();
		await expect(row).toHaveCount(0);
		await expect(bookmark).toHaveAttribute('aria-pressed', 'false');
	});
}

test('CBZ creates page highlights from the header toolbar, not the annotation pane', async ({ page }) => {
	const state = await setup(page, 'cbz', cbzFixture());
	await openAnnotations(page);
	await expectNoAnnotationCreationControls(page);
	expect(highlights(state)).toHaveLength(0);
	await page.getByRole('toolbar', { name: 'Reader Controls', exact: true })
		.getByRole('button', { name: 'Highlight current page', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0]).toMatchObject({
		book_file_id: 31, style: 'highlight', locator: { type: 'cfi', value: expect.stringContaining('epubcfi(') }
	});
	await expect(selectionToolbar(page)).toHaveCount(0);
	await page.reload();
	await openAnnotations(page);
	await expectNoAnnotationCreationControls(page);
	await expect(page.locator('.rp7-excerpt')).toHaveText('Highlight');
	const bookmark = page.getByTestId('reflow-bookmark-toggle');
	await bookmark.click();
	await expect(bookmark).toHaveAttribute('aria-pressed', 'true');
	await expect.poll(() => state.bookmarks.length).toBe(1);
	expect(state.bookmarks[0].label).toBe('Page 1');
	await page.getByRole('tab', { name: 'Bookmarks', exact: true }).click();
	await expect(page.locator('[data-bookmark-label]')).toHaveText('Page 1');
	await bookmark.click();
	await expect(page.locator('[data-bookmark-id]')).toHaveCount(0);
	await expect(bookmark).toHaveAttribute('aria-pressed', 'false');
});
