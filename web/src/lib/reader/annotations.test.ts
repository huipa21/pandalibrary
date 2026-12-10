import { describe, expect, it } from 'vitest';
import {
	annotationForReader, canonicalColor, chapterTitle, DEFAULT_NOTE_COLOR, HIGHLIGHT_COLORS, HIGHLIGHT_HEX, highlightColor, isMarkColor,
	isNoteColor, makeHighlight, markGroup, markInk, MARK_PRESETS, NOTE_COLORS, NOTE_HEX, noteBackground, noteColor,
	resolveMarkColor, sameReflowRange, tintFor, type NoteColor
} from './annotations.js';
import type { Highlight, ReaderSelection } from './types.js';

const selection: ReaderSelection = {
	text: 'A passage', fraction: 0.5, locator: { type: 'pdf', page: 2 }
};

describe('mark colours', () => {
	it('treats only identical CFI ranges as the same reflow range', () => {
		expect(sameReflowRange({ type: 'cfi', value: 'epubcfi(/6/2!/4/4,/1:0,/1:29)' }, { type: 'cfi', value: 'epubcfi(/6/2!/4/4,/1:0,/1:29)' })).toBe(true);
		expect(sameReflowRange({ type: 'cfi', value: 'epubcfi(/6/2!/4/4,/1:0,/1:29)' }, { type: 'cfi', value: 'epubcfi(/6/2!/4/4,/1:0,/1:28)' })).toBe(false);
		// PDF parts share a group id, so re-marking one page must stay a separate update.
		expect(sameReflowRange({ type: 'pdf', page: 3 }, { type: 'pdf', page: 3 })).toBe(false);
	});

	it('accepts legacy names and six-digit hex, and resolves invalid values only for display', () => {
		for (const color of HIGHLIGHT_COLORS) {
			expect(isMarkColor(color)).toBe(true);
			expect(resolveMarkColor(color)).toBe(HIGHLIGHT_HEX[color]);
		}
		expect(isMarkColor('#ff0000')).toBe(true);
		expect(isMarkColor('#FF0000')).toBe(true);
		expect(highlightColor('#ff0000')).toBe('#ff0000');
		expect(highlightColor('#FF0000')).toBe('#ff0000');
		expect(resolveMarkColor('#FF0000')).toBe('#ff0000');
		for (const invalid of ['', 'chartreuse', '#fff', '#12345678', '#gg0000', null, 123]) {
			expect(isMarkColor(invalid)).toBe(false);
		}
		expect(resolveMarkColor('invalid')).toBe(HIGHLIGHT_HEX.yellow);
		expect(MARK_PRESETS).toHaveLength(16);
		expect(MARK_PRESETS.every((preset) => isMarkColor(preset.value))).toBe(true);
	});

	it('names every unified-palette colour in the presets and keeps no raw hex', () => {
		const named = MARK_PRESETS.map((preset) => preset.value);

		// Every picker entry is a palette name, in the existing preset order.
		expect(named).toEqual([
			'yellow', 'orange', 'red', 'pink', 'purple', 'blue', 'cyan', 'green',
			'lime', 'teal', 'indigo', 'rose', 'brown', 'gray', 'slate', 'black'
		]);
		expect([...named].sort()).toEqual([...HIGHLIGHT_COLORS].sort());
		expect(named.every((value) => isNoteColor(value))).toBe(true);
		for (const color of named as NoteColor[]) expect(resolveMarkColor(color)).toBe(HIGHLIGHT_HEX[color]);
	});

	it('selects the same preset for a hex input and for its palette name', () => {
		const presetIndex = (input: string) => {
			const hex = resolveMarkColor(input);
			return MARK_PRESETS.findIndex((preset) => resolveMarkColor(preset.value) === hex);
		};

		for (const color of HIGHLIGHT_COLORS) {
			expect(presetIndex(color)).toBeGreaterThanOrEqual(0);
			expect(presetIndex(HIGHLIGHT_HEX[color])).toBe(presetIndex(color));
			expect(presetIndex(HIGHLIGHT_HEX[color].toUpperCase())).toBe(presetIndex(color));
		}
		for (const preset of MARK_PRESETS) {
			expect(presetIndex(preset.value)).toBe(MARK_PRESETS.indexOf(preset));
		}
		expect(presetIndex('#123456')).toBe(-1);
	});

	it('canonicalises the legacy preset hexes onto the palette names that replaced them', () => {
		const legacy: [string, NoteColor][] = [['#f87171', 'red'], ['#a3e635', 'lime'], ['#2dd4bf', 'teal']];

		for (const [hex, name] of legacy) {
			expect(canonicalColor(hex)).toBe(name);
			expect(canonicalColor(hex.toUpperCase())).toBe(name);
			expect(resolveMarkColor(hex)).toBe(HIGHLIGHT_HEX[name]);
			// Read-time only: the stored value itself is never rewritten.
			expect(highlightColor(hex)).toBe(hex);
			expect(isMarkColor(hex)).toBe(true);
			expect(markInk(hex, 'light')).toBe(HIGHLIGHT_HEX[name]);
			const hexPreset = MARK_PRESETS.findIndex((preset) => resolveMarkColor(preset.value) === resolveMarkColor(hex));
			expect(hexPreset).toBe(MARK_PRESETS.findIndex((preset) => preset.value === name));
		}

		expect(canonicalColor('red')).toBe('red');
		expect(canonicalColor('#FACC15')).toBe('#FACC15');
		expect(resolveMarkColor('#FACC15')).toBe(HIGHLIGHT_HEX.yellow);
		expect(canonicalColor('#123456')).toBe('#123456');
		expect(resolveMarkColor('#123456')).toBe('#123456');
		expect(canonicalColor('chartreuse')).toBe('chartreuse');
	});

	it('shares the sixteen-name palette with the note tints and a saturated hue for each', () => {
		expect(HIGHLIGHT_COLORS).toBe(NOTE_COLORS);
		expect(HIGHLIGHT_COLORS).toEqual([
			'yellow', 'green', 'blue', 'pink', 'orange', 'purple', 'red', 'teal', 'lime', 'gray',
			'cyan', 'indigo', 'rose', 'brown', 'slate', 'black'
		]);
		expect(HIGHLIGHT_HEX).toEqual({
			yellow: '#facc15', green: '#4ade80', blue: '#60a5fa', pink: '#f472b6', orange: '#fb923c',
			purple: '#a78bfa', red: '#ef4444', teal: '#14b8a6', lime: '#84cc16', gray: '#9ca3af',
			cyan: '#22d3ee', indigo: '#818cf8', rose: '#fda4af', brown: '#a16207', slate: '#4b5563', black: '#000000'
		});
		for (const color of HIGHLIGHT_COLORS) {
			expect(isMarkColor(color)).toBe(true);
			expect(resolveMarkColor(color)).toBe(HIGHLIGHT_HEX[color]);
			expect(tintFor(color)).toBe(NOTE_HEX[color]);
			expect(tintFor(color)).not.toBe(HIGHLIGHT_HEX[color]);
		}
		expect(tintFor('chartreuse')).toBe(NOTE_HEX[DEFAULT_NOTE_COLOR]);
		expect(tintFor(null)).toBe(NOTE_HEX[DEFAULT_NOTE_COLOR]);
	});

	it('tints a legacy preset hex like its palette name and any other hex like the default', () => {
		expect(tintFor('#f87171')).toBe(NOTE_HEX.red);
		expect(tintFor('#F87171')).toBe(NOTE_HEX.red);
		expect(tintFor('#f87171')).toBe(tintFor('red'));
		for (const legacy of ['#a3e635', '#2dd4bf']) {
			expect(tintFor(legacy)).toBe(tintFor(canonicalColor(legacy)));
		}
		expect(tintFor('#123456')).toBe(NOTE_HEX[DEFAULT_NOTE_COLOR]);
		expect(tintFor('')).toBe(NOTE_HEX[DEFAULT_NOTE_COLOR]);
		expect(tintFor('red')).toBe(NOTE_HEX.red);
	});

	it('groups the part highlights of one PDF comment behind their shared key', () => {
		const row: Highlight = {
			id: 'part-one', book_id: 1, book_file_id: 2, locator: { type: 'pdf', page: 3, group: 'comment-7' }, position: 0.5,
			text: 'A passage', body_md: '', color: 'yellow', chapter: null, created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		expect(markGroup(row)).toBe('comment-7');
		expect(markGroup({ ...row, locator: { type: 'pdf', page: 3 } })).toBe('part-one');
		expect(markGroup({ ...row, locator: { type: 'pdf', page: 3, group: '' } })).toBe('part-one');
		expect(markGroup({ ...row, locator: { type: 'cfi', value: 'epubcfi(/6/2)' } })).toBe('part-one');
	});

	it('uses relative luminance below 0.2 for dark-tone line ink', () => {
		expect(markInk('#000000', 'light')).toBe('#000000');
		expect(markInk('#000000', 'dark')).toBe('#e5e7eb');
		expect(markInk('#7b7b7b', 'dark')).toBe('#e5e7eb');
		expect(markInk('#7c7c7c', 'dark')).toBe('#7c7c7c');
		expect(markInk('#FFFFFF', 'dark')).toBe('#ffffff');
	});

	it('normalizes new hex values, rejects invalid writes, and keeps stored reader values', () => {
		expect(makeHighlight(1, 2, selection, '#FF0000')).toMatchObject({ data: { color: '#ff0000' } });
		expect(() => makeHighlight(1, 2, selection, 'chartreuse')).toThrow('Invalid highlight color');
		const row: Highlight = {
			id: 'one', book_id: 1, book_file_id: 2, locator: selection.locator, position: 0.5,
			text: selection.text, body_md: '', color: '#FF0000', chapter: null,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		expect(annotationForReader(row, 2, 'pdf')?.color).toBe('#FF0000');
		expect(annotationForReader({ ...row, color: 'unknown' }, 2, 'pdf')?.color).toBe('unknown');
	});

	describe('chapter titles', () => {
		it('stores the chapter of the selection and null when it has none', () => {
			expect(makeHighlight(1, 2, { ...selection, chapter: 'Chapter One' }, 'yellow').data.chapter).toBe('Chapter One');
			expect(makeHighlight(1, 2, selection, 'yellow').data.chapter).toBeNull();
			expect(makeHighlight(1, 2, { ...selection, chapter: '' }, 'yellow').data.chapter).toBeNull();
		});

		it('caps an oversized multi-byte chapter at 512 bytes on a code-point boundary', () => {
			const stored = String(makeHighlight(1, 2, { ...selection, chapter: '中'.repeat(200) }, 'yellow').data.chapter);

			expect(new TextEncoder().encode(stored).length).toBeLessThanOrEqual(512);
			expect(stored).toBe('中'.repeat(170));
			expect(chapterTitle('Short')).toBe('Short');
			expect(chapterTitle(undefined)).toBeNull();
		});
	});
});

describe('note colours', () => {
	it('offers sixteen tints in swatch order with a pastel hex for each', () => {
		expect(NOTE_COLORS).toEqual([
			'yellow', 'green', 'blue', 'pink', 'orange', 'purple', 'red', 'teal', 'lime', 'gray',
			'cyan', 'indigo', 'rose', 'brown', 'slate', 'black'
		]);
		for (const color of NOTE_COLORS) {
			expect(noteColor(color)).toBe(color);
			expect(noteBackground(color)).toBe(NOTE_HEX[color]);
		}
		expect(NOTE_HEX).toEqual({
			yellow: '#fff3af',
			green: '#d9f2d0',
			blue: '#dbe7ff',
			pink: '#ffdce8',
			orange: '#ffe3c4',
			purple: '#e9e0ff',
			red: '#ffd7d5',
			teal: '#d3f4ee',
			lime: '#e8f8c8',
			gray: '#e4e6ea',
			cyan: '#d4f7fb',
			indigo: '#e0e7ff',
			rose: '#ffe4e6',
			brown: '#f3e4d3',
			slate: '#e2e8f0',
			black: '#dcdfe3'
		});
	});

	it('accepts every preset name and legacy hex, and rejects unknown names', () => {
		for (const color of ['teal', 'lime', 'gray', 'red']) {
			expect(makeHighlight(1, 2, selection, color)).toMatchObject({ data: { color } });
		}
		expect(makeHighlight(1, 2, selection, '#FACC15')).toMatchObject({ data: { color: '#facc15' } });
		expect(() => makeHighlight(1, 2, selection, 'chartreuse')).toThrow('Invalid highlight color');
	});

	it('stores one body on the annotation row and keeps it empty for a plain mark', () => {
		expect(makeHighlight(1, 2, selection, 'yellow')).toMatchObject({ entity: 'highlights', data: { body_md: '' } });
		expect(makeHighlight(1, 2, selection, 'yellow', undefined, 'highlight', 'Body 中文'))
			.toMatchObject({ entity: 'highlights', data: { body_md: 'Body 中文' } });
		const existing: Highlight = {
			id: 'one', book_id: 1, book_file_id: 2, locator: selection.locator, position: 0.5,
			text: selection.text, body_md: 'Stored body', color: 'yellow', chapter: null,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};
		expect(makeHighlight(1, 2, selection, 'green', existing)).toMatchObject({ data: { body_md: 'Stored body', color: 'green' } });
	});

	it('treats an image-only comment as a note and writes the attachment hash', () => {
		const image = 'a'.repeat(64);
		const next = 'b'.repeat(64);
		const row: Highlight = {
			id: 'one', book_id: 1, book_file_id: 2, locator: selection.locator, position: 0.5,
			text: selection.text, body_md: '', asset_sha256: image, color: 'yellow', chapter: null,
			created_at: '', updated_at: '', deleted_at: null, rev: 1
		};

		expect(annotationForReader(row, 2, 'pdf')?.hasNote).toBe(true);
		expect(annotationForReader({ ...row, asset_sha256: null }, 2, 'pdf')?.hasNote).toBe(false);
		// No image on a new mark writes the clear/no-image sentinel the backend understands.
		expect(makeHighlight(1, 2, selection, 'yellow')).toMatchObject({ data: { asset_sha256: '' } });
		expect(makeHighlight(1, 2, selection, 'yellow', row)).toMatchObject({ data: { asset_sha256: image } });
		expect(makeHighlight(1, 2, selection, 'yellow', row, 'highlight', 'Body', next))
			.toMatchObject({ data: { body_md: 'Body', asset_sha256: next } });
	});

	it('resolves preset names to sticker tints and falls back for legacy rows', () => {
		for (const color of NOTE_COLORS) {
			expect(noteColor(color)).toBe(color);
			expect(noteBackground(color)).toBe(NOTE_HEX[color]);
		}
		expect(noteColor()).toBe(DEFAULT_NOTE_COLOR);
		expect(noteColor(null)).toBe(DEFAULT_NOTE_COLOR);
		expect(noteColor('chartreuse')).toBe(DEFAULT_NOTE_COLOR);
		expect(noteBackground('#ff0000')).toBe(NOTE_HEX[DEFAULT_NOTE_COLOR]);
	});
});
