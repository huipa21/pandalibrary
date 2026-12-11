import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Highlight } from '../../types.js';
import { percentCss } from '../page-layers.js';
import { changedPages, textMarkPainter, textMarks } from './text-mark-painter.js';
import { ocrNeedsRerun } from './ocr-wiring.js';

const rect = { x: 0.1, y: 0.2, width: 0.3, height: 0.02 };

function highlight(id: string, patch: Partial<Highlight> = {}): Highlight {
	return {
		id, book_id: 1, book_file_id: 31, locator: { type: 'pdf', page: 1, rects: [rect] }, position: 0, text: id,
		body_md: '', color: 'yellow', style: 'highlight', chapter: null, created_at: `2024-01-01T00:00:0${id.length}Z`,
		updated_at: '2024-01-01T00:00:00Z', deleted_at: null, rev: 0, ...patch
	};
}

describe('textMarks', () => {
	it('keeps live PDF marks of the file, oldest first', () => {
		const rows = [
			highlight('newer', { created_at: '2024-02-01T00:00:00Z', color: 'blue', style: 'underline' }),
			highlight('older', { created_at: '2024-01-01T00:00:00Z' }),
			highlight('deleted', { deleted_at: '2024-03-01T00:00:00Z' }),
			highlight('other-file', { book_file_id: 32 }),
			highlight('epub', { locator: { type: 'cfi', value: 'epubcfi(/6/2)' } }),
			highlight('no-rects', { locator: { type: 'pdf', page: 2 } })
		];
		const marks = textMarks(rows, 31);
		expect(marks.map((mark) => mark.id)).toEqual(['older', 'newer']);
		expect(marks[1]).toMatchObject({ page: 1, color: 'blue', style: 'underline', hasNote: false, rects: [rect] });
	});

	it('keeps stored colours and falls back to the highlight style for unknown styles', () => {
		const [mark] = textMarks([highlight('a', { color: 'teal', style: 'wavy' as never })], 31);
		expect(mark).toMatchObject({ color: 'teal', style: 'highlight' });
		expect(textMarks([highlight('hex', { color: '#AABBCC' })], 31)[0].color).toBe('#AABBCC');
	});

	it('flags a mark whose annotation carries a non-empty comment body', () => {
		const marks = textMarks([
			highlight('a', { body_md: 'Body' }),
			highlight('b'),
			highlight('c', { body_md: '   ' })
		], 31);
		expect(marks.map((mark) => mark.hasNote)).toEqual([true, false, false]);
	});

	it('flags an image-only comment as a note', () => {
		const marks = textMarks([
			highlight('img1', { asset_sha256: 'a'.repeat(64) }),
			highlight('none', { asset_sha256: null })
		], 31);
		expect(marks.map((mark) => mark.hasNote)).toEqual([true, false]);
	});

	it('is empty without a file', () => {
		expect(textMarks([highlight('a')], null)).toEqual([]);
	});
});

describe('changedPages', () => {
	const marksOf = (...rows: Highlight[]) => textMarks(rows, 31);
	const onPage = (id: string, page: number, patch: Partial<Highlight> = {}) =>
		highlight(id, { locator: { type: 'pdf', page, rects: [rect] }, ...patch });

	it('repaints every page on the first paint', () => {
		expect([...changedPages(new Map(), marksOf(onPage('a', 1), onPage('b', 3))).pages].sort()).toEqual([1, 3]);
	});

	it('repaints only the pages whose marks changed', () => {
		const first = changedPages(new Map(), marksOf(onPage('a', 1), onPage('b', 3)));
		expect([...changedPages(first.signatures, marksOf(onPage('a', 1), onPage('b', 3))).pages]).toEqual([]);
		expect([...changedPages(first.signatures, marksOf(onPage('a', 1, { color: 'green' }), onPage('b', 3))).pages]).toEqual([1]);
		expect([...changedPages(first.signatures, marksOf(onPage('a', 1))).pages]).toEqual([3]);
		expect([...changedPages(first.signatures, marksOf(onPage('a', 2), onPage('b', 3))).pages].sort()).toEqual([1, 2]);
	});

	it('repaints when a comment body is added', () => {
		const first = changedPages(new Map(), textMarks([onPage('a', 4)], 31));
		expect([...changedPages(first.signatures, textMarks([onPage('a', 4, { body_md: 'Body' })], 31)).pages]).toEqual([4]);
	});
});

describe('textMarkPainter', () => {
	afterEach(() => vi.unstubAllGlobals());

	class Element {
		className = '';
		dataset: Record<string, string> = {};
		attributes: Record<string, string> = {};
		style = { cssText: '', left: '', top: '', setProperty: vi.fn() };
		type = '';
		tabIndex = 0;
		title = '';
		children: Element[] = [];
		constructor(readonly tag: string) {}
		append(child: Element) { this.children.push(child); }
		setAttribute(key: string, value: string) { this.attributes[key] = value; }
		closest() { return null; }
	}

	function paint(rows: Highlight[], width: number, height: number) {
		const layer = new Element('layer');
		vi.stubGlobal('document', {
			createElement: (tag: string) => tag === 'layer' ? layer : new Element(tag),
			createElementNS: (_namespace: string, tag: string) => new Element(tag),
			createDocumentFragment: () => new Element('fragment')
		});
		const marks = textMarks(rows, 31);
		textMarkPainter(() => marks, () => 'Open comment').paint({
			page: 1, layer: document.createElement('layer'), width, height, rotation: 90,
			toCss: percentCss, fromClient: (x, y) => ({ x, y })
		});
		return layer.children[0].children;
	}

	it('paints ink for a mark and only a marker for a comment', () => {
		const painted = paint([
			highlight('a', { style: 'underline' }),
			highlight('b', { body_md: 'Body' })
		], 600, 800);
		expect(painted).toHaveLength(2);
		const mark = painted[0]!;
		const comment = painted[1]!;
		expect(mark).toMatchObject({
			className: 'reader-pdf-highlight', dataset: { annotationId: 'a', style: 'underline', markColor: '#facc15' },
			attributes: { style: 'left:10%;top:20%;width:30%;height:2%' }
		});
		expect(mark.style.setProperty).toHaveBeenCalledWith('--pv-mark', '#facc15');
		expect(mark.style).toMatchObject({ opacity: '1', mixBlendMode: 'normal' });
		expect(comment).toMatchObject({
			className: 'pv-mark-comment', dataset: { annotationId: 'b' }, attributes: { 'aria-label': 'Open comment' },
			type: 'button', tabIndex: -1, title: 'Open comment'
		});
		expect(comment.style.setProperty).toHaveBeenCalledWith('--pv-mark', '#fff3af');
		expect(comment.children[0]).toMatchObject({
			tag: 'svg', attributes: { viewBox: '0 0 16 16', 'aria-hidden': 'true' }
		});
		expect(comment.children[0]!.children[0]!.tag).toBe('path');
	});

	it('paints no text ink under a comment body, only its marker', () => {
		const painted = paint([highlight('a', { color: 'green', body_md: 'Body' })], 600, 800);
		expect(painted).toHaveLength(1);
		expect(painted[0]).toMatchObject({ className: 'pv-mark-comment', dataset: { annotationId: 'a' } });
		expect(painted[0]!.style.setProperty).toHaveBeenCalledWith('--pv-mark', '#d9f2d0');
	});

	it('paints only the marker for a note row that has no body yet', () => {
		const painted = paint([highlight('a', { locator: { type: 'pdf', page: 1, rects: [rect], note: true } })], 600, 800);
		expect(painted).toHaveLength(1);
		expect(painted[0]).toMatchObject({ className: 'pv-mark-comment', dataset: { annotationId: 'a' } });
	});

	it('paints a comment marker for an image-only comment', () => {
		const painted = paint([highlight('a', { asset_sha256: 'a'.repeat(64) })], 600, 800);
		expect(painted).toHaveLength(1);
		expect(painted[0]).toMatchObject({ className: 'pv-mark-comment', dataset: { annotationId: 'a' } });
	});

	it('places the comment marker in the gap after the last rect, centred on the line', () => {
		const comment = paint([highlight('a', { body_md: 'Body' })], 600, 800)[0]!;
		// Right edge 240px + 4px gap; the 22px marker centres on the 160..176px line box.
		expect(parseFloat(comment.style.left)).toBeCloseTo((244 / 600) * 100);
		expect(parseFloat(comment.style.top)).toBeCloseTo((157 / 800) * 100);
	});

	it('flips the comment marker left of the selection at the right page edge', () => {
		const flush = { x: 0.7, y: 0.2, width: 0.3, height: 0.02 };
		const comment = paint([highlight('a', { locator: { type: 'pdf', page: 1, rects: [flush] }, body_md: 'Body' })], 600, 800)[0]!;
		// 604px would leave the page, so the marker moves into the 4px gap on the left: 420 - 4 - 22.
		expect(parseFloat(comment.style.left)).toBeCloseTo((394 / 600) * 100);
		expect(parseFloat(comment.style.top)).toBeCloseTo((157 / 800) * 100);
	});

	it('clamps the comment marker inside the bottom page edge', () => {
		const bottom = { x: 0.1, y: 0.99, width: 0.3, height: 0.01 };
		const comment = paint([highlight('a', { locator: { type: 'pdf', page: 1, rects: [bottom] }, body_md: 'Body' })], 600, 800)[0]!;
		// Centring would put it at 785px; the marker stops at 800 - 22.
		expect(parseFloat(comment.style.left)).toBeCloseTo((244 / 600) * 100);
		expect(parseFloat(comment.style.top)).toBeCloseTo((778 / 800) * 100);
	});
});

describe('ocrNeedsRerun', () => {
	it('re-runs when Auto OCR flips', () => {
		expect(ocrNeedsRerun({ auto: false, tool: 'select' }, { auto: true, tool: 'select' })).toBe(true);
		expect(ocrNeedsRerun({ auto: true, tool: 'hand' }, { auto: false, tool: 'hand' })).toBe(true);
	});

	it('re-runs when switching to Select while Auto OCR is on', () => {
		expect(ocrNeedsRerun({ auto: true, tool: 'hand' }, { auto: true, tool: 'select' })).toBe(true);
		expect(ocrNeedsRerun({ auto: false, tool: 'hand' }, { auto: false, tool: 'select' })).toBe(false);
		expect(ocrNeedsRerun({ auto: true, tool: 'select' }, { auto: true, tool: 'hand' })).toBe(false);
		expect(ocrNeedsRerun({ auto: true, tool: 'select' }, { auto: true, tool: 'select' })).toBe(false);
	});
});
