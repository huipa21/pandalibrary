import { describe, expect, it } from 'vitest';
import { toggleBullets, toggleInline } from './note-format.js';

describe('toggleInline', () => {
	it('wraps a selection and keeps the text selected', () => {
		expect(toggleInline('hello world', 6, 11, 'bold')).toEqual({
			value: 'hello **world**',
			selectionStart: 8,
			selectionEnd: 13
		});
	});

	it('unwraps markers that already surround the selection', () => {
		expect(toggleInline('hello **world**', 8, 13, 'bold')).toEqual({
			value: 'hello world',
			selectionStart: 6,
			selectionEnd: 11
		});
	});

	it.each([
		['bold', '****', 2],
		['italic', '**', 1]
	] as const)('unwraps adjacent %s markers around a caret', (kind, value, caret) => {
		expect(toggleInline(value, caret, caret, kind)).toEqual({
			value: '',
			selectionStart: 0,
			selectionEnd: 0
		});
	});

	it('inserts an empty marker pair at a caret', () => {
		expect(toggleInline('ab', 1, 1, 'bold')).toEqual({
			value: 'a****b',
			selectionStart: 3,
			selectionEnd: 3
		});
	});

	it.each([
		['underline', '<u>note</u>', 3, 7],
		['strikethrough', '~~note~~', 2, 6]
	] as const)('wraps and unwraps %s', (kind, wrapped, start, end) => {
		expect(toggleInline(wrapped, start, end, kind)).toEqual({
			value: 'note',
			selectionStart: 0,
			selectionEnd: 4
		});
		expect(toggleInline('note', 0, 4, kind)).toEqual({
			value: wrapped,
			selectionStart: start,
			selectionEnd: end
		});
	});

	it('keeps bold intact when italic wraps a selection inside it', () => {
		const italic = toggleInline('**word**', 2, 6, 'italic');
		expect(italic).toEqual({ value: '***word***', selectionStart: 3, selectionEnd: 7 });
		expect(toggleInline(italic.value, italic.selectionStart, italic.selectionEnd, 'italic')).toEqual({
			value: '**word**',
			selectionStart: 2,
			selectionEnd: 6
		});
	});

	it('clamps out-of-range offsets instead of throwing', () => {
		expect(toggleInline('abc', -5, 99, 'bold')).toEqual({
			value: '**abc**',
			selectionStart: 2,
			selectionEnd: 5
		});
		expect(toggleInline('', Number.NaN, 3, 'bold')).toEqual({
			value: '****',
			selectionStart: 2,
			selectionEnd: 2
		});
	});

	it('treats reversed offsets as the same range', () => {
		expect(toggleInline('abc', 3, 0, 'bold')).toEqual({
			value: '**abc**',
			selectionStart: 2,
			selectionEnd: 5
		});
	});
});

describe('toggleBullets', () => {
	it('adds a bullet to every line touched by the selection', () => {
		expect(toggleBullets('one\ntwo', 0, 7)).toEqual({
			value: '- one\n- two',
			selectionStart: 0,
			selectionEnd: 11
		});
	});

	it('removes bullets when every touched line already has one', () => {
		expect(toggleBullets('- one\n- two', 0, 11)).toEqual({
			value: 'one\ntwo',
			selectionStart: 0,
			selectionEnd: 7
		});
	});

	it('never doubles bullets on lines that already have one', () => {
		expect(toggleBullets('- one\ntwo', 0, 9)).toEqual({
			value: '- one\n- two',
			selectionStart: 0,
			selectionEnd: 11
		});
	});

	it('leaves blank lines untouched', () => {
		expect(toggleBullets('one\n\ntwo', 0, 8)).toEqual({
			value: '- one\n\n- two',
			selectionStart: 0,
			selectionEnd: 12
		});
	});

	it('keeps the selection on the modified lines after removing bullets', () => {
		expect(toggleBullets('intro\n- one\n- two', 6, 17)).toEqual({
			value: 'intro\none\ntwo',
			selectionStart: 6,
			selectionEnd: 13
		});
	});

	it('starts a bullet on an empty value', () => {
		expect(toggleBullets('', 0, 0)).toEqual({ value: '- ', selectionStart: 2, selectionEnd: 2 });
	});

	it('keeps a caret at the line start when bulleting one line', () => {
		expect(toggleBullets('a\nb', 2, 2)).toEqual({
			value: 'a\n- b',
			selectionStart: 2,
			selectionEnd: 2
		});
	});

	it('preserves CRLF line endings', () => {
		expect(toggleBullets('a\r\nb', 0, 4)).toEqual({
			value: '- a\r\n- b',
			selectionStart: 0,
			selectionEnd: 8
		});
	});
});
