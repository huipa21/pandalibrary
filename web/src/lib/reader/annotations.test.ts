import { describe, expect, it } from 'vitest';
import {
	annotationForReader, chapterTitle, DEFAULT_NOTE_COLOR, HIGHLIGHT_COLORS, HIGHLIGHT_HEX, highlightColor, isMarkColor,
	makeHighlight, makeNote, markInk, MARK_PRESETS, NOTE_COLORS, NOTE_HEX, noteBackground, noteColor, resolveMarkColor
} from './annotations.js';
import type { Highlight, ReaderSelection } from './types.js';

const selection: ReaderSelection = {
	text: 'A passage', fraction: 0.5, locator: { type: 'pdf', page: 2 }
};

describe('mark colours', () => {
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
		for (const invalid of ['', 'red', '#fff', '#12345678', '#gg0000', null, 123]) {
			expect(isMarkColor(invalid)).toBe(false);
		}
		expect(resolveMarkColor('invalid')).toBe(HIGHLIGHT_HEX.yellow);
		expect(MARK_PRESETS).toHaveLength(16);
		expect(MARK_PRESETS.every((preset) => isMarkColor(preset.value))).toBe(true);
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
		expect(() => makeHighlight(1, 2, selection, 'red')).toThrow('Invalid highlight color');
		const row: Highlight = {
			id: 'one', book_id: 1, book_file_id: 2, locator: selection.locator, position: 0.5,
			text: selection.text, color: '#FF0000', chapter: null,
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
	it('offers ten tints in swatch order with a pastel hex for each', () => {
		expect(NOTE_COLORS).toEqual([
			'yellow', 'green', 'blue', 'pink', 'orange', 'purple', 'red', 'teal', 'lime', 'gray'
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
			gray: '#e4e6ea'
		});
	});

	it('accepts every preset name and legacy hex, and rejects unknown names', () => {
		const id = '018f0f7e-7b00-7000-8000-000000000009';
		for (const color of ['teal', 'lime', 'gray', 'red']) {
			expect(makeNote(1, 'Body', 'highlight-id', id, color)).toMatchObject({ data: { color } });
			expect(makeNote(1, 'Body', 'highlight-id', id, color.toUpperCase())).toMatchObject({ data: { color } });
		}
		expect(makeNote(1, 'Body', 'highlight-id', id, '#FACC15')).toMatchObject({ data: { color: '#facc15' } });
		expect(() => makeNote(1, 'Body', 'highlight-id', id, 'chartreuse')).toThrow('Invalid note color.');
	});

	it('stores the chosen sticky-note tint and defaults to yellow', () => {
		expect(makeNote(1, 'Body', 'highlight-id', '018f0f7e-7b00-7000-8000-000000000009'))
			.toMatchObject({ entity: 'notes', data: { color: 'yellow' } });
		expect(makeNote(1, 'Body', 'highlight-id', '018f0f7e-7b00-7000-8000-000000000009', 'GREEN'))
			.toMatchObject({ data: { color: 'green' } });
		expect(makeNote(1, 'Body', 'highlight-id', '018f0f7e-7b00-7000-8000-000000000009', '#FACC15'))
			.toMatchObject({ data: { color: '#facc15' } });
		expect(() => makeNote(1, 'Body', 'highlight-id', '018f0f7e-7b00-7000-8000-000000000009', 'chartreuse'))
			.toThrow('Invalid note color.');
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
