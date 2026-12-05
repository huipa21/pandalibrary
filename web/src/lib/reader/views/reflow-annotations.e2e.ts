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
		bookmarks: [] as Row[],
		page_annotations: [] as Row[]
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
				bookmarks: state.bookmarks, page_annotations: state.page_annotations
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
				bookmarks: state.bookmarks.filter(newer), page_annotations: state.page_annotations.filter(newer)
			} });
		}
		if (path === '/api/v1/sync/push') {
			const { mutations } = route.request().postDataJSON() as { mutations: Mutation[] };
			for (const mutation of mutations) {
				state.rev += 1;
				state.mutations.push(mutation);
				if (mutation.entity !== 'highlights' && mutation.entity !== 'bookmarks' && mutation.entity !== 'page_annotations') continue;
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
		await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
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
		for (const name of ['Copy', 'Highlight', 'Highlight colors', 'Underline', 'Line colors', 'Strikeout', 'Comment', 'Bookmark']) {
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
	await selectionToolbar(page).getByRole('button', { name: 'Highlight colors', exact: true }).click();
	await page.getByRole('radio', { name: 'Blue', exact: true }).click();
	await expect.poll(() => highlights(state).length).toBe(1);
	expect(highlights(state)[0].data).toMatchObject({
		book_id: 21, book_file_id: 31, text: passage, color: 'blue', style: 'highlight',
		locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
	});
	const locator = highlights(state)[0].data.locator;
	await expect(selectionToolbar(page)).toHaveCount(0);

	await selectPassage(page, 'worth');
	await selectionToolbar(page).getByRole('button', { name: 'Line colors', exact: true }).click();
	await page.getByRole('radio', { name: 'Cyan', exact: true }).click();
	await expect(selectionToolbar(page)).toBeVisible();
	expect(highlights(state)).toHaveLength(1);
	for (const [label, style, text] of [
		['Underline', 'underline', 'worth'], ['Strikeout', 'strikeout', 'highlighting.']
	] as const) {
		if (style === 'strikeout') await selectPassage(page, text);
		await selectionToolbar(page).getByRole('button', { name: label, exact: true }).click();
		await expect.poll(() => highlights(state).at(-1)?.data.style).toBe(style);
		expect(highlights(state).at(-1)?.data).toMatchObject({
			// The unified palette stores the preset name; its saturated hex is only the painted ink.
			// Underline keeps the picked line colour; strikeout is always fixed black.
			text, color: style === 'underline' ? 'cyan' : '#000000', style,
			locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
		});
		expect(highlights(state).at(-1)?.data.locator).not.toEqual(locator);
		await expect(selectionToolbar(page)).toHaveCount(0);
	}
	expect(highlights(state)).toHaveLength(3);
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
	await selectPassage(page);
	await expect(selectionToolbar(page).locator('.pv8-split .pv8-colour-dot')).toHaveCSS('background-color', 'rgb(96, 165, 250)');
	await expect(selectionToolbar(page).locator('.pv8-line-caret .pv8-colour-dot')).toHaveCSS('background-color', 'rgb(34, 211, 238)');
	await page.keyboard.press('Escape');
	await openAnnotations(page);
	await expect(page.locator('.rp7-excerpt')).toHaveText([passage, 'worth', 'highlighting.']);
});

test('EPUB annotation pane reflects toolbar comments and highlight edits and deletions', async ({ page }) => {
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
	expect(await row.evaluate((element) => {
		const edit = element.querySelector('.rp7-edit')!;
		const remove = element.querySelector('[data-rp7-delete]')!;
		return !!(edit.compareDocumentPosition(remove) & Node.DOCUMENT_POSITION_FOLLOWING);
	})).toBe(true);
	await row.locator('.rp7-edit').click();
	const details = page.getByRole('dialog', { name: 'Edit', exact: true });
	// The detail pane renders the saved body, while the list excerpt above stays plain text.
	const markdown = details.locator('.reader-markdown');
	await expect(markdown.locator('strong')).toHaveText(['linked']);
	await expect(markdown).toContainText('A linked EPUB comment');
	expect(await markdown.innerText()).not.toContain('**');
	await details.getByRole('combobox', { name: 'Highlight color', exact: true }).selectOption('green');
	await expect.poll(() => state.highlights[0].color).toBe('green');
	// The note tint follows the mark colour, so changing the mark to green turns the comment row green with it.
	await expect(row.locator('.rp7-swatch')).toHaveCSS('background-color', 'rgb(217, 242, 208)');
	await details.getByRole('button', { name: 'Edit', exact: true }).click();
	// Editing a comment swaps the detail card for its sticky note; the two never coexist.
	const editor = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await editor.locator('textarea').fill('Edited **plain** comment');
	await editor.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => state.highlights[0]?.body_md).toBe('Edited **plain** comment');
	// Saving keeps the editor open with the committed body, so closing needs no discard confirm.
	await expect(editor.locator('textarea')).toHaveValue('Edited **plain** comment');
	await expect(editor.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(details).toBeVisible();
	await details.getByRole('button', { name: 'Close annotation details', exact: true }).click();
	await expect(row.locator('.rp7-comment')).toHaveText('Edited **plain** comment');
	await page.getByRole('searchbox', { name: 'Search Annotations', exact: true }).fill('missing');
	await expect(row).toHaveCount(0);
	await page.getByRole('searchbox', { name: 'Search Annotations', exact: true }).fill('plain');
	await expect(row).toHaveCount(1);
	await page.getByRole('searchbox', { name: 'Search Annotations', exact: true }).fill('');
	await page.getByRole('tab', { name: 'Annotations', exact: true }).click();

	const frame = await bookFrame(page);
	const iframe = await frame.frameElement();
	await expect.poll(() => iframe.evaluate((element) =>
		element.parentElement!.querySelectorAll('[data-annotation-note]').length)).toBe(1);
	await iframe.evaluate((element) => {
		element.parentElement!.querySelector('[data-annotation-note]')!
			.dispatchEvent(new MouseEvent('click', { bubbles: true }));
	});
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true }).locator('textarea')).toHaveValue('Edited **plain** comment');
	await page.getByRole('dialog', { name: 'Edit comment', exact: true }).getByRole('button', { name: 'Cancel', exact: true }).click();

	await openAnnotations(page);
	await row.locator('.rp7-edit').click();
	await confirmInApp(page, () => page.getByRole('dialog', { name: 'Edit', exact: true }).getByRole('button', { name: 'Delete', exact: true }).click());
	// Deleting the last comment removes the annotation instead of leaving a bare highlight behind.
	await expect.poll(() => state.highlights.length).toBe(0);
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(row).toHaveCount(0);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await openAnnotations(page);
	await expect(page.locator('.rp7-excerpt')).toHaveText(passage);
	await expect(page.locator('.rp7-swatch')).toHaveClass(/rp7-fill/);
	await expectNoAnnotationCreationControls(page);
});

test('EPUB cancelling an empty toolbar comment removes its new mark but preserves existing highlights', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	const original = state.highlights[0].id;
	// A different range, so the Comment action creates its own mark instead of recolouring this one.
	await selectPassage(page, 'worth');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(2);
	await page.getByRole('dialog').getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	// An empty brand-new comment saves nothing, so closing it needs no discard confirmation.
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0].id).toBe(original);
	await expect.poll(() => state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete').length).toBe(1);
});

test('EPUB cancelling an empty comment on an already marked range keeps the mark and puts its colour back', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Highlight colors', exact: true }).click();
	await page.getByRole('radio', { name: 'Red', exact: true }).click();
	await expect.poll(() => highlights(state).length).toBe(1);
	const mark = state.highlights[0];
	expect(mark).toMatchObject({ color: 'red', style: 'highlight' });

	// Commenting the same range recolours that row instead of adding a duplicate, so the comment
	// owns a mark that the reader already had.
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	await expect.poll(() => state.highlights[0].color).toBe('yellow');
	await page.getByRole('dialog', { name: 'Add comment', exact: true }).getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByRole('dialog')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);

	// Cancelling writes no body and deletes nothing: the reader's own highlight stays, in its own ink.
	await expect.poll(() => state.highlights.length).toBe(1);
	await expect.poll(() => state.highlights[0]?.color).toBe('red');
	expect(state.highlights[0]).toMatchObject({ id: mark.id, color: 'red', style: 'highlight', body_md: '' });
	expect(state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete')).toEqual([]);
	await expect.poll(() => highlights(state).at(-1)?.data.color).toBe('red');
});

test('EPUB switching to another annotation puts a commented mark\'s own colour back', async ({ page }) => {
	const state = await setup(page);
	await openAnnotations(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Highlight colors', exact: true }).click();
	await page.getByRole('radio', { name: 'Red', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(1);
	const markId = state.highlights[0].id as string;
	expect(state.highlights[0]).toMatchObject({ color: 'red', style: 'highlight' });

	// A second annotation gives the open comment card somewhere else to go.
	await selectPassage(page, 'worth');
	await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
	await expect.poll(() => state.highlights.length).toBe(2);
	const otherId = state.highlights.find((row) => row.id !== markId)?.id as string;
	expect(otherId).toBeTruthy();
	expect(otherId).not.toBe(markId);

	// Commenting the same range recolours that row instead of adding a duplicate, so the card owns
	// a mark that the reader already had.
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => state.highlights.find((row) => row.id === markId)?.color).toBe('yellow');
	await expect(page.getByRole('dialog', { name: 'Add comment', exact: true })).toBeVisible();

	// Switching to another annotation instead of cancelling must not leave the note ink behind.
	await page.locator(`[data-panel-entry="${otherId}"] [data-rp7-edit]`).click();
	await expect.poll(() => page.getByRole('dialog', { name: 'Add comment', exact: true }).count()).toBe(0);
	await expect.poll(() => state.highlights.length).toBe(2);
	await expect.poll(() => state.highlights.find((row) => row.id === markId)?.color).toBe('red');
	expect(state.highlights.find((row) => row.id === markId)).toMatchObject({
		id: markId, color: 'red', style: 'highlight', body_md: ''
	});
	expect(state.mutations.filter((mutation) => mutation.entity === 'highlights' && mutation.op === 'delete')).toEqual([]);
	await expect.poll(() => highlights(state).at(-1)?.data.color).toBe('red');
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
	// The created highlight already carries the comment colour key, so mark and card agree after the auto-save.
	await expect.poll(() => state.highlights[0]).toMatchObject({ body_md: 'Saved by closing', color: 'yellow', style: 'highlight' });
	await openAnnotations(page);
	await expect(page.locator('.rp7-comment')).toHaveText('Saved by closing');
	await expect(page.locator('.rp7-swatch')).toHaveClass(/rp7-note-swatch/);
});

test('EPUB commenting an existing red mark keeps its colour instead of recolouring it to the note default', async ({ page }) => {
	const state = await setup(page);
	await selectPassage(page);
	await selectionToolbar(page).getByRole('button', { name: 'Highlight colors', exact: true }).click();
	await page.getByRole('radio', { name: 'Red', exact: true }).click();
	await expect.poll(() => highlights(state).length).toBe(1);
	const mark = state.highlights[0];
	expect(mark).toMatchObject({ color: 'red', style: 'highlight' });

	// Adding the first comment reuses the mark's own hue instead of falling back to the palette default.
	await openAnnotations(page);
	await page.locator('.rp7-entry .rp7-edit').click();
	const details = page.getByRole('dialog', { name: 'Edit', exact: true });
	await details.getByRole('button', { name: 'Add note to highlight', exact: true }).click();
	// Saving flips the card title from "Add comment" to "Edit comment", so match either title.
	const editor = page.getByRole('dialog', { name: /^(?:Add|Edit) comment$/ });
	await expect(editor).toBeVisible();
	await expect(editor).toHaveCSS('background-color', 'rgb(255, 215, 213)');
	await editor.locator('textarea').fill('A red EPUB mark keeps its hue');
	await editor.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => state.highlights[0]).toMatchObject({ id: mark.id, body_md: 'A red EPUB mark keeps its hue', color: 'red' });
	// No yellow upsert lands, so the mark keeps its red ink and its comment card keeps the red tint.
	expect(highlights(state).map((mutation) => mutation.data.color)).not.toContain('yellow');
	await expect.poll(() => state.highlights.find((row) => row.id === mark.id)?.color).toBe('red');
	await editor.getByRole('button', { name: 'Cancel', exact: true }).click();
	// Cancelling the note card closes only the editor; the annotation detail pane stays open behind it.
	await expect(editor).toHaveCount(0);
	await openAnnotations(page);
	await expect(page.locator('.rp7-note-card')).toHaveCSS('background-color', 'rgb(255, 215, 213)');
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
	await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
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
	await selectionToolbar(page).getByRole('button', { name: 'Highlight', exact: true }).click();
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
		await selectionToolbar(page).getByRole('button', { name: 'Underline', exact: true }).click();
		await expect.poll(() => state.highlights.length).toBe(1);
		expect(state.highlights[0]).toMatchObject({
			text: passage, style: 'underline', color: '#000000',
			locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+,.+,.+\)$/) }
		});
		await expect(selectionToolbar(page)).toHaveCount(0);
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

async function chooseInsert(page: Page, type: 'Text' | 'Draw' | 'Image') {
	await page.getByRole('button', { name: 'Insert Text, Drawing or Image', exact: true }).click();
	const menu = page.getByRole('menu', { name: 'Insert Text, Drawing or Image', exact: true });
	await expect(menu.getByRole('menuitem')).toHaveText(['Text', 'Draw', 'Image']);
	await menu.getByRole('menuitem', { name: type, exact: true }).click();
	await expect(page.getByText('Click in the book to place the annotation.')).toBeVisible();
	await expect(page.locator('.reflow-inserts [role="dialog"]')).toHaveCount(0);
}

async function clickBook(page: Page, format = 'epub') {
	if (format === 'cbz') {
		const surface = await page.locator('#reader-surface').boundingBox();
		if (!surface) throw new Error('Comic reader space is unavailable.');
		await page.mouse.click(surface.x + surface.width / 2, surface.y + surface.height / 2);
		return;
	}
	const frame = await bookFrame(page);
	const point = await frame.getByText(passage, { exact: true }).evaluate((element) => {
		const rect = element.getBoundingClientRect();
		const frame = window.frameElement as HTMLElement;
		const viewport = frame.getBoundingClientRect();
		return { x: viewport.left + (rect.left + 40) * viewport.width / frame.offsetWidth,
			y: viewport.top + (rect.top + 10) * viewport.height / frame.offsetHeight };
	});
	await page.mouse.click(point.x, point.y);
}

for (const [format, fixture] of [
	['epub', epubFixture], ['mobi', mobiFixture], ['azw3', azw3Fixture],
	['fb2', fb2Fixture], ['fbz', fbzFixture], ['cbz', cbzFixture]
] as const) {
	test(`${format.toUpperCase()} inserts anchored text only after placement and restores it after navigation and reopen`, async ({ page }) => {
		const state = await setup(page, format, fixture());
		if (format === 'cbz') {
			await page.getByRole('button', { name: /^Zoom/ }).click();
			await page.getByRole('menuitemradio', { name: 'Fit Page', exact: true }).click();
		}
		await chooseInsert(page, 'Text');
		await clickBook(page, format);
		const draft = page.locator('.reflow-inserts [role="dialog"]');
		await draft.getByRole('textbox', { name: 'Text', exact: true }).fill(`Placed ${format} text`);
		await draft.getByRole('button', { name: 'Done', exact: true }).click();
		await expect.poll(() => state.page_annotations.length).toBe(1);
		expect(state.page_annotations[0]).toMatchObject({
			kind: 'text', book_file_id: 31,
			locator: { type: 'cfi', value: expect.stringMatching(/^epubcfi\(.+\)$/),
				rect: { x: expect.any(Number), y: expect.any(Number), width: 0.25, height: 0.2 } },
			data: { text: `Placed ${format} text` }
		});
		const inserted = page.getByRole('button', { name: `Text note: Placed ${format} text`, exact: true });
		await expect(inserted).toBeVisible();
		await page.getByRole('button', { name: 'Next page', exact: true }).click();
		if (format === 'epub') await bookFrame(page, 'Second section');
		await openAnnotations(page);
		await page.locator('[data-panel-jump]').click();
		if (format !== 'cbz') await bookFrame(page, passage);
		await expect(inserted).toBeVisible();
		await page.reload();
		await expect(inserted).toBeVisible();
		await openAnnotations(page);
		await expect(page.locator('.rp7-excerpt')).toContainText(`Placed ${format} text`);
		expect(state.highlights).toHaveLength(0);
	});
}

test('EPUB draw placements persist real strokes and remain available after reopening', async ({ page }) => {
	const state = await setup(page);
	await chooseInsert(page, 'Draw');
	await clickBook(page);
	const draft = page.locator('.reflow-inserts [role="dialog"]');
	const canvas = await draft.getByRole('img', { name: 'Drawing', exact: true }).boundingBox();
	if (!canvas) throw new Error('Drawing surface is unavailable');
	await page.mouse.move(canvas.x + 10, canvas.y + 10);
	await page.mouse.down();
	await page.mouse.move(canvas.x + 50, canvas.y + 40, { steps: 5 });
	await page.mouse.up();
	await draft.getByRole('button', { name: 'Done', exact: true }).click();
	await expect.poll(() => state.page_annotations.length).toBe(1);
	expect(state.page_annotations[0]).toMatchObject({
		kind: 'ink', locator: { type: 'cfi' }, data: { strokes: [expect.any(Array)] }
	});
	await expect(page.locator('.reflow-inserts .content polyline')).toHaveCount(1);
	await page.reload();
	await expect(page.getByRole('button', { name: 'Drawing', exact: true })).toBeVisible();
	await expect(page.locator('.reflow-inserts .content polyline')).toHaveCount(1);
});

test('EPUB image placement reports upload errors without silently discarding the draft and disables offline upload', async ({ page }) => {
	await setup(page);
	await page.route('**/api/v1/me/annotation-assets', (route) =>
		route.fulfill({ status: 500, json: { error: { code: 'internal_error', message: 'Upload failed' } } }));
	await chooseInsert(page, 'Image');
	await clickBook(page);
	const draft = page.locator('.reflow-inserts [role="dialog"]');
	const png = await page.evaluate(() => {
		const canvas = document.createElement('canvas');
		canvas.width = 20; canvas.height = 20;
		canvas.getContext('2d')!.fillRect(0, 0, 20, 20);
		return canvas.toDataURL('image/png').split(',')[1];
	});
	await draft.getByLabel('Image', { exact: true }).setInputFiles({
		name: 'pixel.png', mimeType: 'image/png',
		buffer: Buffer.from(png, 'base64')
	});
	await expect(page.getByRole('alert')).toContainText(/upload|try again/i);
	await expect(draft).toBeVisible();
	await draft.getByRole('button', { name: 'Cancel', exact: true }).click();
	await page.evaluate(() => {
		Object.defineProperty(navigator, 'onLine', { configurable: true, value: false });
		window.dispatchEvent(new Event('offline'));
	});
	await page.getByRole('button', { name: 'Insert Text, Drawing or Image', exact: true }).click();
	await expect(page.getByRole('menuitem', { name: 'Image', exact: true })).toBeDisabled();
	await expect(page.getByRole('menuitem', { name: 'Text', exact: true })).toBeEnabled();
	await expect(page.getByRole('menuitem', { name: 'Draw', exact: true })).toBeEnabled();
});

test('EPUB image placements persist owned asset references and render after reopening', async ({ page }) => {
	const state = await setup(page);
	const png = await page.evaluate(() => {
		const canvas = document.createElement('canvas');
		canvas.width = 20; canvas.height = 20;
		canvas.getContext('2d')!.fillRect(0, 0, 20, 20);
		return canvas.toDataURL('image/png').split(',')[1];
	});
	const hash = 'a'.repeat(64);
	await page.route('**/api/v1/me/annotation-assets', (route) => route.fulfill({ json: {
		asset: { sha256: hash, media_type: 'image/png', size: Buffer.from(png, 'base64').length, width: 20, height: 20 }
	} }));
	await page.route(`**/api/v1/me/annotation-assets/${hash}`, (route) =>
		route.fulfill({ contentType: 'image/png', body: Buffer.from(png, 'base64') }));
	await chooseInsert(page, 'Image');
	await clickBook(page);
	const draft = page.locator('.reflow-inserts [role="dialog"]');
	await draft.getByLabel('Image', { exact: true }).setInputFiles({
		name: 'pixel.png', mimeType: 'image/png', buffer: Buffer.from(png, 'base64')
	});
	await expect(draft.getByRole('button', { name: 'Done', exact: true })).toBeEnabled();
	await draft.getByRole('button', { name: 'Done', exact: true }).click();
	await expect.poll(() => state.page_annotations.length).toBe(1);
	expect(state.page_annotations[0]).toMatchObject({
		kind: 'image', locator: { type: 'cfi' }, data: { asset: hash, media_type: 'image/png', width: 20, height: 20 }
	});
	await page.reload();
	await expect(page.locator('.reflow-inserts .content img')).toBeVisible();
	await expect.poll(() => page.locator('.reflow-inserts .content img').evaluate((image) =>
		(image as HTMLImageElement).naturalWidth)).toBe(20);
});
