import { expect, test, type Locator, type Page } from '@playwright/test';
import axe from 'axe-core';
import { confirmInApp } from '#lib/shell/confirmation.e2e-helper.js';
import { pdfFixture, scannedPdfFixture } from '../../fixtures';

declare global {
	interface Window {
		axe?: typeof axe;
	}
}

const id = (n: number) => `0190f5c2-7a00-7000-8000-${String(n).padStart(12, '0')}`;

// Keep mocked API traffic independent of service-worker caching.
test.use({ serviceWorkers: 'block', bypassCSP: true });
const base = {
	book_id: 21, book_file_id: 31, position: 0, body_md: '',
	created_at: '2026-11-01T10:00:00Z', updated_at: '2026-11-01T10:00:00Z', deleted_at: null, rev: 1
};
const seededMark = {
	...base, id: id(1), locator: { type: 'pdf', page: 1, rects: [{ x: 0.11, y: 0.08, width: 0.42, height: 0.04 }] },
	text: 'First PDF page text', color: 'yellow', style: 'highlight', chapter: null
};

type Push = { entity: string; id: string; op: string; data: Record<string, unknown> };
type Rect = { x: number; y: number; width: number; height: number };

interface Options {
	pdf?: Buffer;
	settings?: Record<string, unknown>;
	highlights?: unknown[];
	language?: string;
	waitFor?: string | null;
}

async function setup(page: Page, options: Options = {}) {
	const bytes = options.pdf ?? pdfFixture();
	const file = { id: 31, format: 'pdf', size_bytes: bytes.length, download_url: `/api/v1/books/21/files/31?v=${'a'.repeat(64)}` };
	const book = {
		id: 21, library_id: 1, title: 'Marks fixture', sort_title: 'Marks fixture', subtitle: null,
		description: null, language: options.language ?? 'en', publisher: null, published_date: null, page_count: null,
		cover_url: null, cover_source: null, authors: [], series: null, tags: [], identifiers: [],
		files: [file], field_sources: [], created_at: base.created_at, updated_at: base.updated_at
	};
	const state = {
		pushes: [] as Push[],
		settings: { pdfLayout: 'single', pdfZoom: 'page-fit', ...options.settings } as Record<string, unknown>,
		highlights: options.highlights ?? []
	};
	await page.route('**/api/v1/**', async (route) => {
		const path = new URL(route.request().url()).pathname;
		if (path === '/api/v1/setup') return route.fulfill({ json: { required: false } });
		if (path === '/api/v1/auth/me') return route.fulfill({ json: { user: { id: 1, username: 'reader', display_name: 'Reader', role: 'user', locale: 'en' } } });
		if (path === '/api/v1/books/21') return route.fulfill({ json: { book } });
		if (path === '/api/v1/books/21/files/31') return route.fulfill({ contentType: 'application/octet-stream', body: bytes });
		if (path === '/api/v1/me/books/21') {
			return route.fulfill({ json: { user_book: null, progress: null, highlights: state.highlights, bookmarks: [] } });
		}
		if (path === '/api/v1/me/settings') {
			return route.fulfill({ json: { settings: [{ key: 'reader.pdf', value: state.settings, updated_at: base.updated_at, rev: 1 }] } });
		}
		if (path === '/api/v1/sync/pull') {
			return route.fulfill({ json: { cursor: 1, user_books: [], reading_progress: [], highlights: [], bookmarks: [], user_settings: [] } });
		}
		if (path === '/api/v1/sync/push') {
			const { mutations }: { mutations: Push[] } = route.request().postDataJSON();
			state.pushes.push(...mutations);
			for (const mutation of mutations) {
				if (mutation.entity !== 'highlights') continue;
				const previous = state.highlights.find((row): row is Record<string, unknown> =>
					typeof row === 'object' && row !== null && 'id' in row && row.id === mutation.id);
				state.highlights = state.highlights.filter((row) =>
					typeof row !== 'object' || row === null || !('id' in row) || row.id !== mutation.id);
				if (mutation.op === 'upsert') {
					state.highlights.push({ ...base, ...previous, ...mutation.data, id: mutation.id });
				}
			}
			return route.fulfill({ json: { results: mutations.map((_: unknown, index: number) => ({ index, status: 'applied' })) } });
		}
		return route.fulfill({ json: { items: [], next_cursor: null } });
	});
	page.on('dialog', (dialog) => dialog.dismiss());
	await page.goto('/read/21/31');
	if (options.waitFor === null) await expect(page.locator('.reader-pdf-page').first()).toBeVisible({ timeout: 30_000 });
	else await expect(page.locator('.reader-pdf-text').first()).toContainText(options.waitFor ?? 'First PDF page text', { timeout: 30_000 });
	return state;
}

/** Selects from the start of the text item containing `from` to the end of the one containing `to`. */
async function selectText(page: Page, from: string, to = from) {
	await page.evaluate(([start, end]) => {
		const items = [...document.querySelectorAll('.reader-pdf .textLayer span')].filter((span) => !span.children.length);
		const find = (text: string) => {
			const item = items.find((span) => span.textContent?.includes(text));
			if (!item?.firstChild) throw new Error(`Missing text ${text}`);
			return item.firstChild as Text;
		};
		const first = find(start);
		const last = find(end);
		const range = document.createRange();
		range.setStart(first, 0);
		range.setEnd(last, last.length);
		const selection = document.getSelection()!;
		selection.removeAllRanges();
		selection.addRange(range);
	}, [from, to]);
}

const selectionToolbar = (page: Page) => page.getByRole('toolbar', { name: 'Selection actions', exact: true });
const markToolbar = (page: Page) => page.getByRole('dialog', { name: 'Mark actions', exact: true });
const highlightPushes = (state: { pushes: Push[] }) => state.pushes.filter((row) => row.entity === 'highlights' && row.op === 'upsert');
type Style = 'highlight' | 'underline' | 'strikeout';

/** A style radio lands the ink immediately and opens that style's colour panel. */
async function openPalette(toolbar: Locator, style: Exclude<Style, 'strikeout'>) {
	const popover = toolbar.locator('.pv8-palette-popover');
	await toolbar.locator(`[data-mark-style="${style}"]`).click();
	await expect(popover).toBeVisible();
	return popover;
}

async function pickColour(toolbar: Locator, style: Exclude<Style, 'strikeout'>, colour: string) {
	const popover = await openPalette(toolbar, style);
	await popover.locator(`[data-color="${colour}"]`).click();
	await expect(popover).toHaveCount(0);
}

/** Opens a new comment on the first page text and returns the popover wrapper. */
async function openCommentPopover(page: Page) {
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const popover = page.getByTestId('pv8-comment');
	await expect(popover).toBeVisible();
	return popover;
}

test('the toolbar docks to the bottom of a 360 px viewport for a mouse selection', async ({ page }) => {
	await page.setViewportSize({ width: 360, height: 740 });
	await setup(page, { settings: { pdfZoom: 'page-width' } });
	const span = page.locator('.reader-pdf-text span').filter({ hasText: 'First PDF page text' }).first();
	const box = (await span.boundingBox())!;
	await page.mouse.move(box.x + 1, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width - 1, box.y + box.height / 2, { steps: 8 });
	await page.mouse.up();
	const toolbar = selectionToolbar(page);
	await expect(toolbar).toBeVisible();
	const bar = (await toolbar.boundingBox())!;
	expect(bar.x).toBeGreaterThanOrEqual(0);
	expect(bar.x + bar.width).toBeLessThanOrEqual(360);
	// Narrow screens dock the toolbar to the bottom edge instead of floating above the selection.
	expect(740 - (bar.y + bar.height)).toBeLessThanOrEqual(16);
	expect(bar.y).toBeGreaterThan(box.y + box.height);
	for (const style of ['highlight', 'underline', 'strikeout'] as const) {
		await expect(toolbar.locator(`[data-mark-style="${style}"]`)).toBeVisible();
	}
	for (const name of ['Copy', 'Comment', 'Bookmark']) {
		await expect(toolbar.getByRole('button', { name, exact: true })).toBeVisible();
	}
	await page.screenshot({ path: test.info().outputPath('selection-toolbar-360.png') });
	await page.keyboard.press('Escape');
	await expect(toolbar).toHaveCount(0);
});

test('copies the selection, keeps it, and the style group is reachable by keyboard', async ({ page, context }) => {
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await expect(selectionToolbar(page)).toBeVisible();
	await page.locator('#reader-surface').focus();
	await page.keyboard.press('Tab');
	const toolbar = selectionToolbar(page);
	await expect(toolbar.locator('[data-mark-style="highlight"]')).toBeFocused();
	// Arrow keys belong to the style radiogroup: moving right lands that style and opens its palette.
	await page.keyboard.press('ArrowRight');
	await expect(toolbar.locator('[data-mark-style="underline"]')).toBeFocused();
	await expect.poll(() => highlightPushes(state).at(-1)?.data.style).toBe('underline');
	await expect(toolbar.locator('.pv8-palette-popover')).toBeVisible();
	await page.keyboard.press('Escape');
	await expect(toolbar.locator('[data-mark-style="underline"]')).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(selectionToolbar(page)).toHaveCount(0);
	await expect(page.locator('#reader-surface')).toBeFocused();

	// Copy keeps the native selection, so a following style click would still act on the same text.
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Copy', exact: true }).click();
	await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe('First PDF page text');
	await expect.poll(() => page.evaluate(() => document.getSelection()?.toString())).toBe('First PDF page text');
});

test('every colour and style lands a mark and paints the matching element', async ({ page }) => {
	const state = await setup(page);
	const colours = ['yellow', 'green', 'blue', 'pink', 'orange', 'purple'];
	for (const [index, colour] of colours.entries()) {
		await selectText(page, 'First PDF page text');
		// The style button lands the mark, then one swatch recolours that same row.
		await pickColour(selectionToolbar(page), 'highlight', colour);
		await expect.poll(() => highlightPushes(state).length).toBe((index + 1) * 2);
		const pushed = highlightPushes(state).at(-1)!;
		expect(pushed.data).toMatchObject({ color: colour, style: 'highlight', text: 'First PDF page text', locator: { type: 'pdf', page: 1 } });
		await expect(page.locator(`.reader-pdf-highlight[data-annotation-id="${pushed.id}"]`)).toHaveAttribute('data-style', 'highlight');
	}
	expect(await page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('purple');
	for (const [style, color] of [['underline', '#000000'], ['strikeout', '#000000'], ['highlight', 'purple']] as const) {
		await selectText(page, 'First PDF page text');
		await selectionToolbar(page).locator(`[data-mark-style="${style}"]`).click();
		await expect.poll(() => highlightPushes(state).at(-1)?.data.style).toBe(style);
		const pushed = highlightPushes(state).at(-1)!;
		expect(pushed.data.color).toBe(color);
		await expect(page.locator(`.reader-pdf-highlight[data-annotation-id="${pushed.id}"]`)).toHaveAttribute('data-style', style);
		// The palette stays on the text; two Escapes close it and then the toolbar.
		await page.keyboard.press('Escape');
		await page.keyboard.press('Escape');
		await expect(selectionToolbar(page)).toHaveCount(0);
	}
	expect(highlightPushes(state)).toHaveLength(15);
	await page.reload();
	await expect(page.locator('.reader-pdf-text').first()).toContainText('First PDF page text');
	await selectText(page, 'First PDF page text');
	await expect(selectionToolbar(page).locator('[data-mark-style="highlight"]')).toHaveAttribute('aria-checked', 'false');
	const palette = await openPalette(selectionToolbar(page), 'highlight');
	await expect(palette.locator('[data-color="purple"]')).toHaveAttribute('aria-checked', 'true');
});

test('new highlights are yellow and both line styles are black by default', async ({ page }) => {
	const state = await setup(page);
	for (const [style, color] of [
		['underline', '#000000'],
		['strikeout', '#000000'],
		['highlight', 'yellow']
	] as const) {
		await selectText(page, 'First PDF page text');
		await selectionToolbar(page).locator(`[data-mark-style="${style}"]`).click();
		await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ style, color });
		const pushed = highlightPushes(state).at(-1)!;
		const mark = page.locator(`.reader-pdf-highlight[data-annotation-id="${pushed.id}"]`);
		await expect(mark).toHaveAttribute('data-style', style);
		await expect(mark).toHaveCSS('opacity', style === 'highlight' ? '0.35' : '1');
		await expect(mark).toHaveCSS('mix-blend-mode', style === 'highlight' ? 'multiply' : 'normal');
		await page.keyboard.press('Escape');
		await page.keyboard.press('Escape');
	}
});

test('a strikeout has no colour picker and paints fixed black', async ({ page }) => {
	const strikeout = { ...seededMark, id: id(9), color: 'pink', style: 'strikeout' };
	await setup(page, { highlights: [strikeout] });
	const mark = page.locator(`.reader-pdf-highlight[data-annotation-id="${strikeout.id}"]`);
	await expect(mark).toBeVisible();
	await expect(mark).toHaveAttribute('data-mark-color', '#000000');
	await expect.poll(() => mark.evaluate((element) => getComputedStyle(element).getPropertyValue('--pv-mark').trim())).toBe('#000000');
	await mark.click();
	const toolbar = markToolbar(page);
	await expect(toolbar.locator('[data-mark-style="strikeout"]')).toHaveAttribute('aria-checked', 'true');
	// A strikeout is fixed black: its style button lands the ink but never opens a colour panel.
	await toolbar.locator('[data-mark-style="strikeout"]').click();
	await expect(toolbar.locator('.pv8-palette-popover')).toHaveCount(0);
	await expect(toolbar.locator('.pv8-palette')).toHaveCount(0);
	await expect(toolbar.locator('[data-color="pink"]')).toHaveCount(0);
});

test('preset and custom colours persist separately and a hex mark syncs and renders after reload', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await pickColour(selectionToolbar(page), 'highlight', 'red');
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	expect(highlightPushes(state).at(-1)?.data.color).toBe('red');
	const highlight = highlightPushes(state).at(-1)!;
	await page.keyboard.press('Escape');
	await page.keyboard.press('Escape');

	await selectText(page, 'First PDF page text');
	await pickColour(selectionToolbar(page), 'underline', 'cyan');
	await expect.poll(() => highlightPushes(state).length).toBe(4);
	await expect(selectionToolbar(page)).toBeVisible();
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.line'))).toBe('cyan');

	// The line style button already landed the row, so the custom slot recolours that underline.
	await selectionToolbar(page).locator('[data-mark-style="underline"]').click();
	const palette = selectionToolbar(page).locator('.pv8-palette-popover');
	await expect(palette).toBeVisible();
	const picker = palette.locator('input[type="color"]');
	await picker.evaluate((input) => input.addEventListener('click', (event) => {
		event.preventDefault();
		input.setAttribute('data-picker-opened', 'true');
	}));
	await palette.getByRole('radio', { name: 'Custom…', exact: true }).click();
	await expect(picker).toHaveAttribute('data-picker-opened', 'true');
	await picker.evaluate((element) => {
		if (!(element instanceof HTMLInputElement)) throw new Error('Missing color picker');
		element.value = '#123456';
		element.dispatchEvent(new Event('change', { bubbles: true }));
	});
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.custom'))).toBe('#123456');
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ color: '#123456', style: 'underline' });
	const line = highlightPushes(state).at(-1)!;
	expect(line.id).not.toBe(highlight.id);

	await page.reload();
	await expect(page.locator('.reader-pdf-text').first()).toContainText('First PDF page text');
	const paintedHighlight = page.locator(`.reader-pdf-highlight[data-annotation-id="${highlight.id}"]`);
	await expect.poll(() => paintedHighlight.evaluate((element) => getComputedStyle(element).getPropertyValue('--pv-mark').trim())).toBe('#ef4444');
	const painted = page.locator(`.reader-pdf-highlight[data-annotation-id="${line.id}"]`);
	await expect(painted).toHaveAttribute('data-style', 'underline');
	await expect.poll(() => painted.evaluate((element) => getComputedStyle(element).getPropertyValue('--pv-mark').trim())).toBe('#123456');
	await selectText(page, 'First PDF page text');
	const toolbar = selectionToolbar(page);
	const highlightPalette = await openPalette(toolbar, 'highlight');
	await expect(highlightPalette.locator('[data-color="red"]')).toHaveAttribute('aria-checked', 'true');
	await page.keyboard.press('Escape');
	await toolbar.locator('[data-mark-style="underline"]').click();
	await expect(toolbar.locator('.pv8-palette-popover').getByRole('radio', { name: 'Custom…', exact: true })).toHaveAttribute('aria-checked', 'true');
});

test('mark palettes use a 2D keyboard grid, including the custom slot', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	const toolbar = selectionToolbar(page);
	const palette = await openPalette(toolbar, 'highlight');
	await expect(palette.getByRole('radio')).toHaveCount(17);
	const boxes = await palette.getByRole('radio').evaluateAll((buttons) =>
		buttons.map((button) => {
			const { x, y, width, height } = button.getBoundingClientRect();
			return { x, y, width, height };
		})
	);
	// Eight equal squares per row: width 100% of an 8-column grid with a 1:1 aspect ratio.
	expect(boxes.every((box) => box.width > 0 && Math.abs(box.width - box.height) < 0.5)).toBe(true);
	expect(boxes.slice(0, 8).every((box) => box.y === boxes[0].y && box.width === boxes[0].width)).toBe(true);
	expect(boxes.slice(8, 16).every((box) => box.y === boxes[8].y && box.y > boxes[0].y)).toBe(true);
	expect(boxes[16].y).toBeGreaterThan(boxes[8].y);
	const popoverBox = (await toolbar.locator('.pv8-palette-popover').boundingBox())!;
	const toolbarBox = (await toolbar.boundingBox())!;
	expect(Math.abs(popoverBox.x - toolbarBox.x)).toBeLessThanOrEqual(1);
	expect(Math.abs(popoverBox.width - toolbarBox.width)).toBeLessThanOrEqual(1);
	const yellow = palette.getByRole('radio', { name: 'Yellow', exact: true });
	const lime = palette.getByRole('radio', { name: 'Lime', exact: true });
	const custom = palette.getByRole('radio', { name: 'Custom…', exact: true });
	await expect(custom.locator('.pv8-custom-inner')).toHaveCSS('background-color', 'rgb(255, 255, 255)');
	await expect(yellow).toBeFocused();
	await page.keyboard.press('ArrowDown');
	await expect(lime).toBeFocused();
	await page.keyboard.press('ArrowDown');
	await expect(custom).toBeFocused();
	await page.keyboard.press('ArrowUp');
	await expect(lime).toBeFocused();
	await page.keyboard.press('ArrowRight');
	await expect(palette.getByRole('radio', { name: 'Teal', exact: true })).toBeFocused();
	await page.keyboard.press('Home');
	await expect(yellow).toBeFocused();
	await page.keyboard.press('End');
	await expect(custom).toBeFocused();
	await page.keyboard.press('Escape');
	await expect(toolbar.locator('[data-mark-style="highlight"]')).toBeFocused();
	await toolbar.locator('[data-mark-style="underline"]').click();
	const linePalette = toolbar.locator('.pv8-palette-popover');
	await expect(linePalette.locator('[data-color="lime"]')).toBeEnabled();
	await page.keyboard.press('Home');
	await page.keyboard.press('ArrowDown');
	await expect(linePalette.getByRole('radio', { name: 'Lime', exact: true })).toBeFocused();
	await page.keyboard.press('Space');
	await expect(linePalette).toHaveCount(0);
	// The underline style button landed one black row; the swatch recolours that same row.
	expect(highlightPushes(state)).toHaveLength(2);
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ style: 'underline', color: 'lime' });
});

test('the selection palette stays inside a short reader viewport', async ({ page }) => {
	await page.setViewportSize({ width: 360, height: 240 });
	await setup(page, { settings: { pdfZoom: 'page-width' } });
	await selectText(page, 'First PDF page text');
	const popover = await openPalette(selectionToolbar(page), 'underline');
	const viewport = page.locator('.reader-pdf');
	await expect.poll(async () => {
		const [paletteBox, viewportBox] = await Promise.all([popover.boundingBox(), viewport.boundingBox()]);
		return !!paletteBox && !!viewportBox &&
			paletteBox.y >= viewportBox.y && paletteBox.y + paletteBox.height <= viewportBox.y + viewportBox.height;
	}).toBe(true);
	await expect(popover.getByRole('radio', { name: 'Custom…', exact: true })).toBeInViewport();
});

test('dark tone repaints line ink and highlight blend without changing stored colours', async ({ page }) => {
	const line = { ...seededMark, id: id(2), color: '#000000', style: 'underline' };
	const state = await setup(page, { highlights: [seededMark, line] });
	const viewport = page.locator('.reader-pdf');
	const mark = page.locator(`.reader-pdf-highlight[data-annotation-id="${line.id}"]`);
	const highlight = page.locator(`.reader-pdf-highlight[data-annotation-id="${seededMark.id}"]`);
	const ink = () => mark.evaluate((element) => getComputedStyle(element, '::after').backgroundColor);
	await expect(mark).toBeVisible();
	await expect.poll(ink).toBe('rgb(0, 0, 0)');
	await viewport.evaluate((element) => element.setAttribute('data-tone', 'dark'));
	await expect.poll(ink).toBe('rgb(229, 231, 235)');
	await expect(highlight).toHaveCSS('mix-blend-mode', 'screen');
	await expect(highlight).toHaveCSS('opacity', '0.35');
	await expect(mark).toHaveAttribute('data-mark-color', '#000000');
	await viewport.evaluate((element) => element.setAttribute('data-tone', 'light'));
	await expect(viewport).toHaveAttribute('data-tone', 'light');
	await expect(mark).toHaveAttribute('data-mark-color', '#000000');
	await expect.poll(ink).toBe('rgb(0, 0, 0)');
	await expect(highlight).toHaveCSS('mix-blend-mode', 'multiply');
	await viewport.evaluate((element) => {
		element.removeAttribute('data-tone');
		element.setAttribute('data-theme', 'dark');
	});
	await expect.poll(ink).toBe('rgb(229, 231, 235)');
	await expect(highlight).toHaveCSS('mix-blend-mode', 'screen');
	await viewport.evaluate((element) => element.setAttribute('data-theme', 'light'));
	await expect.poll(ink).toBe('rgb(0, 0, 0)');
	expect(state.pushes.filter((row) => row.entity === 'highlights')).toHaveLength(0);
});

test('recolouring an existing mark remembers its style family without changing its colour on style switches', async ({ page }) => {
	const state = await setup(page, { highlights: [seededMark] });
	await page.locator('.reader-pdf-highlight').first().click();
	const toolbar = markToolbar(page);
	await pickColour(toolbar, 'highlight', 'blue');
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('blue');
	await toolbar.locator('[data-mark-style="underline"]').click();
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ color: 'blue', style: 'underline' });
	await pickColour(toolbar, 'underline', 'red');
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.line'))).toBe('red');
	await toolbar.locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ color: 'red', style: 'highlight' });
	expect(await page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('blue');
});

test('marking the same PDF range twice keeps one row', async ({ page }) => {
	const state = await setup(page);
	const strikeout = selectionToolbar(page).locator('[data-mark-style="strikeout"]');
	await selectText(page, 'First PDF page text');
	await strikeout.click();
	await expect.poll(() => highlightPushes(state)).toHaveLength(1);
	// Re-selecting the identical range must update that row, not append a duplicate mark.
	await selectText(page, 'First PDF page text');
	await strikeout.click();
	await expect.poll(() => highlightPushes(state)).toHaveLength(2);
	await expect.poll(() => state.highlights.length).toBe(1);
	expect(state.highlights[0]).toMatchObject({ style: 'strikeout' });
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(1);
});

test('an existing mark offers lookup, wordbook and bookmark for its own text', async ({ page }) => {
	const state = await setup(page, { highlights: [seededMark] });
	const lookups: unknown[] = [];
	const entries: unknown[] = [];
	await page.route('**/api/v1/dictionary/status', (route) => route.fulfill({
		json: { directions: [{ from: 'en', to: 'zh', sources: ['fixture'] }], sources: [] }
	}));
	await page.route('**/api/v1/wordbooks', (route) => route.fulfill({
		json: {
			wordbooks: [{
				id: 1, name: 'Default', description: '', entry_count: 0, book_count: 0,
				is_default: true, archived: false, created_at: base.created_at, updated_at: base.updated_at
			}]
		}
	}));
	await page.route('**/api/v1/books/21/word-lookups', (route) => {
		lookups.push(route.request().postDataJSON());
		return route.fulfill({
			json: {
				result: { query: seededMark.text, term: seededMark.text, from: 'en', to: 'zh', entries: [] },
				word: null, recorded: true, limit_reached: false
			}
		});
	});
	await page.route('**/api/v1/wordbooks/entries', (route) => {
		entries.push(route.request().postDataJSON());
		return route.fulfill({ json: { entry: {} } });
	});
	const toolbar = markToolbar(page);
	const expectedLocator = { type: 'pdf', page: 1, rects: seededMark.locator.rects };

	await page.locator('.reader-pdf-highlight').first().click();
	await expect(toolbar).toBeVisible();
	await toolbar.getByTestId('pv8-mark-lookup').click();
	await expect.poll(() => lookups.length).toBe(1);
	expect(lookups[0]).toMatchObject({
		kind: 'phrase', text: seededMark.text,
		source: { book_file_id: 31, locator: expectedLocator, fraction: 0 }
	});
	await expect(page.locator('.dict-query')).toHaveText(seededMark.text);
	await page.keyboard.press('Escape');
	await expect(toolbar).toBeVisible();

	await toolbar.getByTestId('selection-wordbook-add').click();
	await toolbar.getByTestId('wordbook-destination-1').click();
	await expect.poll(() => entries.length).toBe(1);
	expect(entries[0]).toMatchObject({
		kind: 'phrase', text: seededMark.text,
		source: { book_id: 21, book_file_id: 31, locator: expectedLocator, fraction: 0 }
	});
	await expect(toolbar).toHaveCount(0);

	await page.locator('.reader-pdf-highlight').first().click();
	await toolbar.getByRole('button', { name: 'Bookmark', exact: true }).click();
	await expect.poll(() => state.pushes.filter((row) => row.entity === 'bookmarks')).toHaveLength(1);
	expect(state.pushes.find((row) => row.entity === 'bookmarks')?.data).toMatchObject({
		label: seededMark.text, locator: expectedLocator, position: 0
	});
});

test('a mark without text keeps only the appearance actions', async ({ page }) => {
	const pageOnly = {
		...seededMark, id: id(2), text: '',
		locator: { type: 'pdf', page: 1, rects: [{ x: 0.11, y: 0.5, width: 0.32, height: 0.04 }] }
	};
	await setup(page, { highlights: [pageOnly] });
	await page.locator('.reader-pdf-highlight').first().click();
	const toolbar = markToolbar(page);
	await expect(toolbar).toBeVisible();
	await expect(toolbar.getByTestId('pv8-mark-lookup')).toHaveCount(0);
	await expect(toolbar.getByTestId('selection-wordbook-add')).toHaveCount(0);
	await expect(toolbar.getByRole('button', { name: 'Bookmark', exact: true })).toHaveCount(0);
	await expect(toolbar.getByRole('button', { name: 'Delete mark', exact: true })).toBeVisible();
});

for (const theme of ['light', 'dark']) {
	test(`mark palettes pass axe in the ${theme} theme`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await setup(page, { highlights: [seededMark], settings: { theme } });
		await page.addScriptTag({ content: axe.source });
		const violations = async (selector: string) => page.evaluate(async (target) => {
			const element = document.querySelector(target);
			if (!element || !window.axe) throw new Error('Missing palette or axe');
			const results = await window.axe.run(element);
			return results.violations.map(({ id, impact, nodes }) => ({
				id, impact, nodes: nodes.map(({ html, failureSummary }) => ({ html, failureSummary }))
			}));
		}, selector);
		await selectText(page, 'First PDF page text');
		await openPalette(selectionToolbar(page), 'highlight');
		expect(await violations('[data-testid="pv8-selection-toolbar"]')).toEqual([]);
		await page.keyboard.press('Escape');
		await openPalette(selectionToolbar(page), 'underline');
		expect(await violations('[data-testid="pv8-selection-toolbar"]')).toEqual([]);
		await page.keyboard.press('Escape');
		await page.keyboard.press('Escape');
		await page.locator('.reader-pdf-highlight').first().click();
		await expect(markToolbar(page)).toBeVisible();
		expect(await violations('[data-testid="pv8-mark-toolbar"]')).toEqual([]);
		await markToolbar(page).getByRole('button', { name: 'Add comment', exact: true }).click();
		const note = page.getByTestId('pv8-comment');
		await expect(page.getByRole('dialog', { name: 'Add comment', exact: true })).toBeVisible();
		await expect(note).toBeVisible();
		expect(await violations('[data-testid="pv8-comment"]')).toEqual([]);
		await note.getByRole('button', { name: 'Note color', exact: true }).click();
		await expect(note.getByRole('radiogroup', { name: 'Note color', exact: true })).toBeVisible();
		expect(await violations('[data-testid="pv8-comment"]')).toEqual([]);
		await note.locator('textarea').fill('An **axe** checked note');
		await note.getByRole('button', { name: 'Preview', exact: true }).click();
		await expect(note.locator('.sticky-note-preview')).toBeVisible();
		expect(await violations('[data-testid="pv8-comment"]')).toEqual([]);
	});
}

test('comment saves a note with a marker, and closing an empty comment removes the mark', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const popover = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await expect(popover).toBeVisible();
	// Header: colour and cancel, but no delete for a comment that was never saved.
	await expect(popover.getByRole('button', { name: 'Note color', exact: true })).toBeVisible();
	await expect(popover.getByRole('button', { name: 'Cancel', exact: true })).toBeVisible();
	await expect(popover.getByRole('button', { name: 'Delete note', exact: true })).toHaveCount(0);
	for (const name of ['Bold', 'Italic', 'Underline', 'Strikethrough', 'Bullet List']) {
		await expect(popover.getByRole('button', { name, exact: true })).toBeVisible();
	}
	const editor = popover.locator('textarea');
	await expect(editor).toBeFocused();
	// The editor opens in write mode; one toggle previews and never replaces the stored Markdown.
	await expect(popover.getByRole('button', { name: 'Preview', exact: true })).toHaveAttribute('aria-pressed', 'false');
	await expect(popover.locator('.sticky-note-preview')).toHaveCount(0);
	await expect(popover.getByRole('button', { name: 'Save note', exact: true })).toBeDisabled();
	await editor.fill('A **useful** comment');
	await expect(editor).toHaveValue('A **useful** comment');
	// Typing must not rename the dialog: its name depends on whether the note already exists.
	await expect(popover).toBeVisible();
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true })).toHaveCount(0);
	await expect(popover.getByRole('button', { name: 'Save note', exact: true })).toBeEnabled();
	await expect(popover.locator('.cm-editor, .reader-note-preview, .sticky-note-preview')).toHaveCount(0);
	await page.screenshot({ path: test.info().outputPath('sticky-note-comment.png') });
	await popover.getByRole('button', { name: 'Save note' }).click();
	// Saving keeps the editor open on the saved note: the card renames itself and offers deletion.
	const saved = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(saved).toBeVisible();
	await expect(page.getByTestId('pv8-comment')).toBeVisible();
	await expect(saved.getByRole('textbox')).toHaveValue('A **useful** comment');
	await expect(saved.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	const mark = highlightPushes(state)[0];
	// The body travels on the annotation row itself: saving adds no second entity.
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	expect(highlightPushes(state).at(-1)?.id).toBe(mark.id);
	expect(highlightPushes(state).at(-1)?.data).toMatchObject({ body_md: 'A **useful** comment' });
	// A second save updates the same annotation instead of creating another one.
	await saved.getByRole('textbox').fill('A **useful** comment, edited');
	await saved.getByRole('button', { name: 'Save note' }).click();
	await expect.poll(() => highlightPushes(state).length).toBe(3);
	expect(highlightPushes(state).every((row) => row.id === mark.id)).toBe(true);
	await expect.poll(() => highlightPushes(state).at(-1)?.data.body_md).toBe('A **useful** comment, edited');
	const marker = page.locator(`.pv-mark-comment[data-annotation-id="${mark.id}"]`);
	await expect(marker).toBeVisible();
	await expect(marker.locator('svg')).toHaveCount(1);
	// Cancel is still the way out; the card covers the marker until it closes.
	await saved.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);
	await marker.click();
	const reopened = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(reopened.getByRole('textbox')).toHaveValue('A **useful** comment, edited');
	await expect(reopened.locator('.cm-editor, .reader-note-preview, .sticky-note-preview')).toHaveCount(0);
	// A saved note owns a row, so the header offers deletion as well.
	await expect(reopened.getByRole('button', { name: 'Delete note', exact: true })).toBeVisible();
	await reopened.getByRole('button', { name: 'Cancel' }).click();
	await expect(reopened).toHaveCount(0);

	await page.locator('#reader-surface').focus();
	await page.keyboard.press('End');
	await expect(page.locator('.reader-pdf-page[data-page="2"] .reader-pdf-text')).toContainText('Second PDF page text');
	await selectText(page, 'Second PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect(page.getByRole('dialog', { name: 'Add comment', exact: true })).toBeVisible();
	const pageTwo = page.locator('.reader-pdf-page[data-page="2"] .pv-mark-comment');
	await expect(pageTwo).toHaveCount(1);
	// Closing an empty new comment is a drop, not a discard prompt: the note row the Comment
	// action created goes away with the card, and the page keeps no text ink for it.
	await expect(page.locator('.reader-pdf-page[data-page="2"] .reader-pdf-highlight')).toHaveCount(0);
	await page.getByRole('dialog', { name: 'Add comment', exact: true }).getByRole('button', { name: 'Cancel' }).click();
	const second = highlightPushes(state).at(-1)!;
	await expect.poll(() => state.pushes.some((row) => row.entity === 'highlights' && row.op === 'delete' && row.id === second.id)).toBe(true);
	await expect(pageTwo).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
});

test('commenting an existing red mark adds an independent note and leaves the highlight red', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await pickColour(selectionToolbar(page), 'highlight', 'red');
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	const mark = highlightPushes(state).at(-1)!;
	expect(mark.data).toMatchObject({ color: 'red', style: 'highlight' });
	const painted = page.locator(`.reader-pdf-highlight[data-annotation-id="${mark.id}"]`);
	await expect(painted).toHaveAttribute('data-mark-color', '#ef4444');
	await page.keyboard.press('Escape');
	await page.keyboard.press('Escape');

	// A comment is its own row: its tint comes from the note palette, never from the red mark.
	await painted.click();
	await markToolbar(page).getByRole('button', { name: 'Add comment', exact: true }).click();
	const popover = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await expect(popover).toBeVisible();
	await expect(popover).toHaveCSS('background-color', 'rgb(255, 243, 175)');
	await popover.getByRole('button', { name: 'Note color', exact: true }).click();
	await expect(popover.getByRole('radio', { name: 'Yellow', exact: true })).toHaveAttribute('aria-checked', 'true');

	await popover.locator('textarea').fill('A red mark keeps its hue');
	await popover.getByRole('button', { name: 'Save note', exact: true }).click();
	await expect.poll(() => highlightPushes(state).length).toBe(4);
	const note = highlightPushes(state).at(-1)!;
	expect(note.id).not.toBe(mark.id);
	expect(note.data).toMatchObject({ body_md: 'A red mark keeps its hue', color: 'yellow' });
	// The red highlight itself was never rewritten, and the page keeps its red ink.
	expect(highlightPushes(state).filter((row) => row.id === mark.id).at(-1)?.data.color).toBe('red');
	await expect(painted).toHaveAttribute('data-mark-color', '#ef4444');
	await expect(page.locator(`.pv-mark-comment[data-annotation-id="${note.id}"]`)).toBeVisible();
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('red');
});

test('closing a comment with text auto-saves the note instead of asking to discard it', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const popover = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await popover.locator('textarea').fill('Kept by auto-save');
	await popover.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	const mark = highlightPushes(state)[0];
	await expect.poll(() => highlightPushes(state).some((row) => row.id === mark.id && row.data.body_md === 'Kept by auto-save')).toBe(true);
	// The comment paints only its marker, and that marker reopens the saved body.
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(0);
	const marker = page.locator(`.pv-mark-comment[data-annotation-id="${mark.id}"]`);
	await expect(marker).toBeVisible();
	await marker.click();
	const reopened = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(reopened.getByRole('textbox')).toHaveValue('Kept by auto-save');
	// Closing an already saved comment with unchanged text writes nothing new.
	const writes = highlightPushes(state).length;
	await page.keyboard.press('Escape');
	await expect(reopened).toHaveCount(0);
	expect(highlightPushes(state).length).toBe(writes);
});

test('clearing a saved comment to blank reverts to its stored body when the card closes', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const popover = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await popover.locator('textarea').fill('Stored body');
	await popover.getByRole('button', { name: 'Save note', exact: true }).click();
	const saved = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(saved.getByRole('textbox')).toHaveValue('Stored body');
	await saved.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);
	const mark = highlightPushes(state)[0];
	// Creating the comment and saving its body are two upserts of the same annotation.
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	expect(highlightPushes(state).at(-1)?.data.body_md).toBe('Stored body');
	const writes = highlightPushes(state).length;
	const marker = page.locator(`.pv-mark-comment[data-annotation-id="${mark.id}"]`);
	await expect(marker).toBeVisible();

	// Blanking a note that already saved is a revert, not a delete: the comment keeps its anchor.
	await marker.click();
	const reopened = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(reopened.getByRole('textbox')).toHaveValue('Stored body');
	await reopened.getByRole('textbox').fill('   ');
	await reopened.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
	await page.waitForTimeout(300);
	// Nothing was written and nothing was deleted, so the marker still reopens the stored body.
	expect(highlightPushes(state)).toHaveLength(writes);
	expect(state.pushes.filter((row) => row.op === 'delete')).toEqual([]);
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(0);
	await expect(marker).toBeVisible();
	await marker.click();
	await expect(page.getByRole('dialog', { name: 'Edit comment', exact: true }).getByRole('textbox')).toHaveValue('Stored body');
});

test('a cross-page comment is one note anchored at the last page and closing it empty removes it', async ({ page }) => {
	const state = await setup(page, { settings: { pdfLayout: 'single-continuous', pdfZoom: 0.5 } });
	await expect(page.locator('.reader-pdf-page[data-page="2"] .reader-pdf-text')).toContainText('Second PDF page text');
	await selectText(page, 'First PDF page text', 'Second PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	await expect.poll(() => highlightPushes(state).length).toBe(1);
	const note = highlightPushes(state)[0];
	// The note anchors on the range end, so it never paints either page's text.
	expect(note.data).toMatchObject({ color: 'yellow', style: 'highlight', locator: { type: 'pdf', page: 2, note: true } });
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(0);
	await expect(page.locator('.pv-mark-comment')).toHaveCount(1);
	await page.getByRole('dialog', { name: 'Add comment', exact: true }).getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect.poll(() => state.pushes.filter((row) => row.entity === 'highlights' && row.op === 'delete').length).toBe(1);
	await expect(page.locator('.pv-mark-comment')).toHaveCount(0);
	await expect(page.locator('#app-confirmation')).toHaveCount(0);
});

test('deleting an open comment from the sidebar closes its editor', async ({ page }) => {
	await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const popover = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await popover.locator('textarea').fill('Removed while editing');
	await popover.getByRole('button', { name: 'Save note', exact: true }).click();
	await page.keyboard.press('Escape');
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);

	await page.getByRole('tab', { name: 'Annotations', exact: true }).click();
	const row = page.locator('.rp7-entry').filter({ hasText: 'Removed while editing' });
	await expect(row).toHaveCount(1);
	await page.locator('.pv-mark-comment').click();
	const editor = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(editor).toBeVisible();
	await confirmInApp(page, () => row.locator('[data-rp7-delete]').click(), true, (message) => {
		expect(message).toBe('Delete this comment and its highlight?');
	});
	await expect(editor).toHaveCount(0);
	await expect(row).toHaveCount(0);
	await expect(page.locator('.pv-mark-comment')).toHaveCount(0);
});

test('note preview renders the Markdown and the Preview toggle hands the same source back to the field', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const note = page.getByRole('dialog', { name: 'Add comment', exact: true });
	const editor = note.locator('textarea');
	const previewToggle = note.getByRole('button', { name: 'Preview', exact: true });
	const rendered = note.locator('.sticky-note-preview');
	await expect(editor).toBeFocused();
	// Issue 3: a focused note field shows no dark ring, only the note's own paper colour.
	await expect(note).toHaveCSS('background-color', 'rgb(255, 243, 175)');
	await expect(editor).toHaveCSS('outline-style', 'none');
	await expect(editor).toHaveCSS('border-top-width', '0px');
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'false');

	await editor.fill('A **bold** and ~~struck~~ note');
	await previewToggle.click();
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'true');
	await expect(editor).toHaveCount(0);
	await expect(rendered).toHaveCSS('color', 'rgb(73, 61, 27)');
	await expect(rendered.locator('strong')).toHaveText('bold');
	await expect(rendered.locator('s, del')).toHaveText('struck');
	// Rendering is a view only: the stored body stays Markdown.
	await expect(note).not.toContainText('**bold**');
	await previewToggle.click();
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'false');
	await expect(editor).toBeFocused();
	await expect(editor).toHaveValue('A **bold** and ~~struck~~ note');

	// An empty note previews as instructions rather than as a blank card.
	await editor.fill('');
	await previewToggle.click();
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'true');
	await expect(rendered).toContainText('Nothing to preview yet.');
	await expect(note.getByRole('button', { name: 'Save note', exact: true })).toBeDisabled();

	// A format button is a write-mode action: it returns to the field and applies to the selection.
	await previewToggle.click();
	await editor.fill('hello');
	await page.keyboard.press('ControlOrMeta+a');
	await previewToggle.click();
	await note.getByRole('button', { name: 'Bold', exact: true }).click();
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'false');
	await expect(editor).toBeFocused();
	await expect(editor).toHaveValue('**hello**');

	// Save keeps working from preview, and the note is stored as Markdown. The card stays open on
	// the saved note, so the next step closes it explicitly instead of expecting a dismissal.
	await previewToggle.click();
	await expect(previewToggle).toHaveAttribute('aria-pressed', 'true');
	await page.keyboard.press('ControlOrMeta+Enter');
	await expect(page.getByTestId('pv8-comment')).toBeVisible();
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ body_md: '**hello**' });
	await page.keyboard.press('Escape');
	await expect(page.getByTestId('pv8-comment')).toHaveCount(0);

	// Cancel works from preview too, on an already saved note.
	await page.locator('.pv-mark-comment').first().click();
	const reopened = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	const reopenedToggle = reopened.getByRole('button', { name: 'Preview', exact: true });
	await reopenedToggle.click();
	await expect(reopenedToggle).toHaveAttribute('aria-pressed', 'true');
	await page.keyboard.press('Escape');
	await expect(reopened).toHaveCount(0);
});

test('sticky note palette recolours a new comment and the format toggles wrap the selection', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Comment', exact: true }).click();
	const note = page.getByRole('dialog', { name: 'Add comment', exact: true });
	await expect(note).toBeVisible();
	await expect(note).toHaveCSS('background-color', 'rgb(255, 243, 175)');
	await note.getByRole('button', { name: 'Note color', exact: true }).click();
	const palette = note.getByRole('radiogroup', { name: 'Note color', exact: true });
	await expect(palette).toBeVisible();
	await expect(palette.getByRole('radio')).toHaveCount(16);
	for (const name of [
		'Yellow', 'Green', 'Blue', 'Pink', 'Orange', 'Purple', 'Red', 'Teal',
		'Lime', 'Gray', 'Cyan', 'Indigo', 'Rose', 'Brown', 'Slate', 'Black'
	]) {
		await expect(palette.getByRole('radio', { name, exact: true })).toBeVisible();
	}
	await expect(palette.getByRole('radio', { name: 'Yellow', exact: true })).toHaveAttribute('aria-checked', 'true');
	await expect(palette.getByRole('radio', { name: 'Green', exact: true })).toHaveAttribute('aria-checked', 'false');
	await palette.getByRole('radio', { name: 'Green', exact: true }).click();
	await expect(palette).toHaveCount(0);
	await expect(note).toHaveCSS('background-color', 'rgb(217, 242, 208)');

	const editor = note.locator('textarea');
	await editor.fill('hello');
	await editor.press('ControlOrMeta+a');
	await note.getByRole('button', { name: 'Bold', exact: true }).click();
	await expect(editor).toHaveValue('**hello**');
	await expect(note.getByRole('button', { name: 'Bold', exact: true })).toHaveAttribute('aria-pressed', 'true');
	await editor.press('End');
	await page.keyboard.press('Enter');
	await page.keyboard.type('item');
	await expect(editor).toHaveValue('**hello**\nitem');
	await note.getByRole('button', { name: 'Bullet List', exact: true }).click();
	await expect(editor).toHaveValue('**hello**\n- item');
	await note.getByRole('button', { name: 'Save note', exact: true }).click();
	// The card stays open on the saved note under its new name, keeping the stored body.
	const saved = page.getByRole('dialog', { name: 'Edit comment', exact: true });
	await expect(saved.getByRole('textbox')).toHaveValue('**hello**\n- item');
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ color: 'green', body_md: '**hello**\n- item' });
	await saved.getByRole('button', { name: 'Cancel', exact: true }).click();
	await expect(saved).toHaveCount(0);
});

test('dragging the note header moves the popover and it stays put while the reader scrolls', async ({ page }) => {
	await setup(page);
	const popover = await openCommentPopover(page);
	const before = (await popover.boundingBox())!;
	const handle = popover.locator('[data-note-drag]');
	const grip = (await handle.boundingBox())!;
	await handle.hover();
	await page.mouse.down();
	await page.mouse.move(grip.x + grip.width / 2 - 80, grip.y + grip.height / 2 + 40, { steps: 8 });
	await page.mouse.up();
	const dragged = (await popover.boundingBox())!;
	expect(Math.abs(dragged.x - (before.x - 80))).toBeLessThanOrEqual(6);
	expect(Math.abs(dragged.y - (before.y + 40))).toBeLessThanOrEqual(6);
	// Geometry belongs to the reader session: scrolling must not snap the note back to its anchor.
	await page.locator('.reader-pdf').evaluate((element) => element.scrollBy(0, 200));
	const scrolled = (await popover.boundingBox())!;
	expect(Math.abs(scrolled.x - dragged.x)).toBeLessThanOrEqual(2);
	expect(Math.abs(scrolled.y - dragged.y)).toBeLessThanOrEqual(2);
});

test('dragging the bottom-right handle resizes the note', async ({ page }) => {
	await setup(page);
	const popover = await openCommentPopover(page);
	const before = (await popover.boundingBox())!;
	const handle = popover.locator('[data-note-resize="se"]');
	const grip = (await handle.boundingBox())!;
	await handle.hover();
	await page.mouse.down();
	await page.mouse.move(grip.x + grip.width / 2 + 60, grip.y + grip.height / 2 + 40, { steps: 6 });
	await page.mouse.up();
	const resized = (await popover.boundingBox())!;
	expect(Math.abs(resized.width - (before.width + 60))).toBeLessThanOrEqual(8);
	expect(Math.abs(resized.height - (before.height + 40))).toBeLessThanOrEqual(8);
	const viewport = page.viewportSize()!;
	expect(resized.x).toBeGreaterThanOrEqual(0);
	expect(resized.y).toBeGreaterThanOrEqual(0);
	expect(resized.x + resized.width).toBeLessThanOrEqual(viewport.width);
	expect(resized.y + resized.height).toBeLessThanOrEqual(viewport.height);
});

test('bookmark pushes the selection label and position', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).getByRole('button', { name: 'Bookmark', exact: true }).click();
	await expect.poll(() => state.pushes.find((row) => row.entity === 'bookmarks')?.data).toMatchObject({
		label: 'First PDF page text', locator: { type: 'pdf', page: 1, rects: [expect.any(Object)] }
	});
	await expect(page.getByText('Bookmarked page 1')).toBeAttached();
	await expect(selectionToolbar(page)).toHaveCount(0);
});

test('a cross-page selection in continuous mode creates one mark per page', async ({ page }) => {
	const state = await setup(page, { settings: { pdfLayout: 'single-continuous', pdfZoom: 0.5 } });
	await expect(page.locator('.reader-pdf-page[data-page="2"] .reader-pdf-text')).toContainText('Second PDF page text');
	await selectText(page, 'First PDF page text', 'Second PDF page text');
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	const [first, second] = highlightPushes(state);
	expect(first.data).toMatchObject({ text: 'First PDF page text', locator: { page: 1 } });
	expect(second.data).toMatchObject({ text: 'Second PDF page text', locator: { page: 2 } });
	expect(second.data.position as number).toBeGreaterThan(first.data.position as number);
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(2);
});

test('the mark toolbar recolours, restyles, deletes and Undo restores', async ({ page }) => {
	const state = await setup(page, { highlights: [seededMark] });
	const mark = page.locator(`.reader-pdf-highlight[data-annotation-id="${seededMark.id}"]`);
	await expect(mark).toHaveCount(1);
	await mark.click();
	const toolbar = markToolbar(page);
	await expect(toolbar).toBeVisible();
	await expect(toolbar.locator('[data-mark-style="highlight"]')).toHaveAttribute('aria-checked', 'true');
	await page.screenshot({ path: test.info().outputPath('mark-toolbar-light.png') });
	let palette = await openPalette(toolbar, 'highlight');
	await expect(palette.locator('[data-color="yellow"]')).toHaveAttribute('aria-checked', 'true');
	await palette.locator('[data-color="blue"]').click();
	await expect.poll(() => highlightPushes(state).at(-1)?.data.color).toBe('blue');
	await expect.poll(() => page.evaluate(() => localStorage.getItem('pandalibrary.mark-color.highlight'))).toBe('blue');
	await toolbar.locator('[data-mark-style="underline"]').click();
	await expect.poll(() => highlightPushes(state).at(-1)?.data).toMatchObject({ color: 'blue', style: 'underline' });
	await expect(mark).toHaveAttribute('data-style', 'underline');
	await toolbar.getByRole('button', { name: 'Delete mark', exact: true }).click();
	await expect.poll(() => state.pushes.some((row) => row.op === 'delete' && row.id === seededMark.id)).toBe(true);
	await expect(mark).toHaveCount(0);
	await expect(toolbar).toHaveCount(0);
	await page.getByTestId('pv8-toast').getByRole('button', { name: 'Undo', exact: true }).click();
	await expect.poll(() => highlightPushes(state).filter((row) => row.id === seededMark.id).length).toBe(4);
	expect(highlightPushes(state).at(-1)!.data).toMatchObject({ color: 'blue', style: 'underline' });
	await expect(mark).toHaveAttribute('data-style', 'underline');
});

test('a mark made at rotation 90 is stored in unrotated page space', async ({ page }) => {
	const state = await setup(page);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => highlightPushes(state).length).toBe(1);
	await page.locator('#reader-surface').focus();
	await page.keyboard.press('Escape');
	await page.keyboard.press('Escape');
	await page.keyboard.press('r');
	await expect(page.locator('.textLayer').first()).toHaveAttribute('data-main-rotation', '90');
	await expect(page.locator('.reader-pdf-text').first()).toContainText('First PDF page text');
	const turned = (await page.locator('.reader-pdf-highlight').first().boundingBox())!;
	expect(turned.height).toBeGreaterThan(turned.width);
	await page.locator('.reader-pdf-highlight').first().click();
	await markToolbar(page).getByRole('button', { name: 'Delete mark', exact: true }).click();
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(0);
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).locator('[data-mark-style="underline"]').click();
	await expect.poll(() => highlightPushes(state).length).toBe(2);
	const [upright, rotated] = highlightPushes(state).map((row) => (row.data.locator as { rects: Rect[] }).rects);
	expect(rotated).toHaveLength(upright.length);
	for (const key of ['x', 'y', 'width', 'height'] as const) expect(Math.abs(rotated[0][key] - upright[0][key])).toBeLessThan(0.01);
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(1);
	const painted = (await page.locator('.reader-pdf-highlight').first().boundingBox())!;
	expect(painted.height).toBeGreaterThan(painted.width);
});

test('Hand mode shows no selection toolbar when dragging', async ({ page }) => {
	await setup(page);
	await page.getByRole('button', { name: 'Select tool' }).click();
	await expect(page.locator('#reader-surface')).toHaveAttribute('data-tool', 'hand');
	const box = (await page.locator('.reader-pdf-text span').first().boundingBox())!;
	await page.mouse.move(box.x + 1, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width - 1, box.y + box.height / 2, { steps: 8 });
	await page.mouse.up();
	await page.waitForTimeout(300);
	await expect(selectionToolbar(page)).toHaveCount(0);
});

test('offline marks are queued in the outbox and painted', async ({ page }) => {
	const state = await setup(page);
	await page.route('**/api/v1/sync/push', (route) => route.abort('internetdisconnected'));
	await selectText(page, 'First PDF page text');
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect(page.locator('.reader-pdf-highlight')).toHaveCount(1);
	const id = await page.locator('.reader-pdf-highlight').getAttribute('data-annotation-id');
	await expect.poll(() => page.evaluate(async () => {
		const request = indexedDB.open('pandalibrary-offline');
		const db = await new Promise<IDBDatabase>((resolve, reject) => {
			request.onsuccess = () => resolve(request.result);
			request.onerror = () => reject(request.error);
		});
		try {
			const rows = db.transaction('outbox', 'readonly').objectStore('outbox').getAll();
			return JSON.stringify(await new Promise<unknown[]>((resolve, reject) => {
				rows.onsuccess = () => resolve(rows.result);
				rows.onerror = () => reject(rows.error);
			}));
		} finally { db.close(); }
	})).toContain(id!);
	expect(highlightPushes(state)).toHaveLength(0);
});

for (const theme of ['light', 'dark']) {
	test(`palette and mark toolbar in the ${theme} theme`, async ({ page }) => {
		await page.addInitScript((value) => localStorage.setItem('pandalibrary.theme', value), theme);
		await setup(page, { highlights: [seededMark], settings: { theme } });
		await selectText(page, 'First PDF page text');
		await expect((await openPalette(selectionToolbar(page), 'highlight')).getByRole('radiogroup', { name: 'Highlight colors' })).toBeVisible();
		await page.screenshot({ path: test.info().outputPath(`palette-${theme}.png`) });
		await page.keyboard.press('Escape');
		await page.keyboard.press('Escape');
		await page.locator('.reader-pdf-highlight').first().click();
		await expect(markToolbar(page)).toBeVisible();
		await page.screenshot({ path: test.info().outputPath(`mark-toolbar-${theme}.png`) });
		await markToolbar(page).getByRole('button', { name: 'Add comment', exact: true }).click();
		const comment = page.getByRole('dialog', { name: 'Add comment', exact: true });
		const editor = comment.locator('textarea');
		await editor.fill('A **readable** comment');
		await expect(editor).toHaveValue('A **readable** comment');
		await expect(comment.locator('.cm-editor, .reader-note-preview, .sticky-note-preview')).toHaveCount(0);
		await expect(editor).toHaveCSS('color', 'rgb(73, 61, 27)');
		// Focus must not paint a ring in either theme: the card keeps its pastel colour.
		await expect(editor).toHaveCSS('outline-style', 'none');
		await expect(comment.getByRole('button', { name: 'Preview', exact: true })).toHaveAttribute('aria-pressed', 'false');
		await expect(comment.getByRole('button', { name: 'Note color', exact: true })).toBeVisible();
		for (const name of ['Bold', 'Italic', 'Underline', 'Strikethrough', 'Bullet List']) {
			await expect(comment.getByRole('button', { name, exact: true })).toBeVisible();
		}
	});
}

async function scannedPage(page: Page) {
	await page.goto('about:blank');
	const png = await page.evaluate(() => {
		const canvas = document.createElement('canvas');
		canvas.width = 1200;
		canvas.height = 480;
		const context = canvas.getContext('2d')!;
		context.fillStyle = 'white';
		context.fillRect(0, 0, canvas.width, canvas.height);
		context.fillStyle = 'black';
		context.font = '64px serif';
		context.fillText('Scanned PDF sample', 70, 180);
		return canvas.toDataURL('image/png').split(',')[1];
	});
	return scannedPdfFixture([{ png: Buffer.from(png, 'base64'), width: 600, height: 240 }]);
}

test('scanned pages are recognized, marked with the recognized text, and the switch removes OCR text', async ({ page }) => {
	test.slow();
	await page.addInitScript(() => localStorage.setItem('pandalibrary.pdf-ocr', 'true'));
	const pdf = await scannedPage(page);
	const state = await setup(page, { pdf, waitFor: null });
	const text = page.locator('.pv-ocr-text');
	await expect(text).toContainText('Scanned', { timeout: 60_000 });
	const span = text.locator('span').filter({ hasText: 'Scanned' }).first();
	const box = (await span.boundingBox())!;
	await page.mouse.move(box.x + 1, box.y + box.height / 2);
	await page.mouse.down();
	await page.mouse.move(box.x + box.width - 1, box.y + box.height / 2, { steps: 8 });
	await page.mouse.up();
	await selectionToolbar(page).locator('[data-mark-style="highlight"]').click();
	await expect.poll(() => highlightPushes(state)[0]?.data.text).toContain('Scanned');
	await expect(page.locator('.reader-pdf-highlight')).not.toHaveCount(0);
	await page.getByRole('button', { name: 'Page Display', exact: true }).click();
	await page.getByRole('menuitemcheckbox', { name: 'Auto OCR' }).click();
	await expect(text).toHaveCount(0);
	await expect(page.locator('.reader-pdf-highlight')).not.toHaveCount(0);
});
