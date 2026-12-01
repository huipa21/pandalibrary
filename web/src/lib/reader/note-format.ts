/**
 * Pure markdown formatting helpers for the plain `<textarea>` note editor.
 *
 * The caller owns the textarea element, the undo stack and caret restoration; these
 * helpers only rewrite the string and report the selection that belongs to it. They
 * are DOM-free so they can run in tests and during SSR.
 */

export type InlineFormat = 'bold' | 'italic' | 'underline' | 'strikethrough';

export interface FormatResult {
	value: string;
	selectionStart: number;
	selectionEnd: number;
}

interface Markers {
	open: string;
	close: string;
}

const MARKERS: Record<InlineFormat, Markers> = {
	bold: { open: '**', close: '**' },
	italic: { open: '*', close: '*' },
	underline: { open: '<u>', close: '</u>' },
	strikethrough: { open: '~~', close: '~~' }
};

const BULLET_PREFIX = '- ';
const LEADING_SPACE = /^[ \t]*/;

interface Line {
	/** Offset of the line's first character in the source string. */
	start: number;
	/** Line text without the trailing `\n`. A `\r` from `\r\n` line endings is kept. */
	text: string;
}

interface LineEdit {
	/** Line offset where the bullet is inserted or removed. */
	index: number;
	/** Length change applied to every offset at or after `index`. */
	delta: number;
}

function clamp(value: string, index: number): number {
	if (!Number.isFinite(index)) return 0;
	return Math.min(Math.max(Math.trunc(index), 0), value.length);
}

function ordered(value: string, start: number, end: number): { start: number; end: number } {
	const from = clamp(value, start);
	const to = clamp(value, end);
	return from <= to ? { start: from, end: to } : { start: to, end: from };
}

/**
 * Single-character markers are ambiguous: the `*` of an italic toggle may be half of a
 * `**` bold pair. Such a marker is only claimed when its run is odd, so `**word**`
 * becomes `***word***` and unwrapping italic returns to `**word**` instead of `*word*`.
 */
function claimsMarkers(value: string, from: number, to: number, markers: Markers): boolean {
	if (from < markers.open.length) return false;
	if (value.slice(from - markers.open.length, from) !== markers.open) return false;
	if (value.slice(to, to + markers.close.length) !== markers.close) return false;
	if (markers.open.length > 1 || markers.open !== markers.close) return true;
	const char = markers.open;
	let before = 0;
	while (from - before > 0 && value[from - before - 1] === char) before += 1;
	let after = 0;
	while (to + after < value.length && value[to + after] === char) after += 1;
	return before % 2 === 1 && after % 2 === 1;
}

export function toggleInline(
	value: string,
	start: number,
	end: number,
	kind: InlineFormat
): FormatResult {
	const { open, close } = MARKERS[kind];
	const { start: from, end: to } = ordered(value, start, end);
	const wrapsSelection = claimsMarkers(value, from, to, { open, close });

	if (wrapsSelection) {
		return {
			value: value.slice(0, from - open.length) + value.slice(from, to) + value.slice(to + close.length),
			selectionStart: from - open.length,
			selectionEnd: to - open.length
		};
	}

	return {
		value: value.slice(0, from) + open + value.slice(from, to) + close + value.slice(to),
		selectionStart: from + open.length,
		selectionEnd: to + open.length
	};
}

function splitLines(value: string): Line[] {
	const lines: Line[] = [];
	let start = 0;
	for (;;) {
		const newline = value.indexOf('\n', start);
		if (newline === -1) {
			lines.push({ start, text: value.slice(start) });
			return lines;
		}
		lines.push({ start, text: value.slice(start, newline) });
		start = newline + 1;
	}
}

function lineIndexAt(lines: Line[], position: number): number {
	let low = 0;
	let high = lines.length - 1;
	while (low < high) {
		const mid = Math.ceil((low + high) / 2);
		if (lines[mid].start <= position) low = mid;
		else high = mid - 1;
	}
	return low;
}

function indentOf(text: string): number {
	return LEADING_SPACE.exec(text)?.[0].length ?? 0;
}

function hasBullet(text: string): boolean {
	return text.startsWith(BULLET_PREFIX, indentOf(text));
}

/**
 * Bullets are toggled as a set: a touched line is only stripped when every touched
 * non-empty line already has one, so mixed ranges end up uniformly bulleted instead
 * of gaining `- - ` prefixes.
 */
function lineEdit(text: string, remove: boolean): LineEdit | null {
	const index = indentOf(text);
	if (remove && hasBullet(text)) return { index, delta: -BULLET_PREFIX.length };
	if (!remove && !hasBullet(text)) return { index, delta: BULLET_PREFIX.length };
	return null;
}

export function toggleBullets(value: string, start: number, end: number): FormatResult {
	const { start: from, end: to } = ordered(value, start, end);
	const lines = splitLines(value);
	const lastIndex = lineIndexAt(lines, to > from ? to - 1 : from);
	const firstIndex = lineIndexAt(lines, from);

	const touched: number[] = [];
	for (let index = firstIndex; index <= lastIndex; index += 1) {
		if (lines[index].text.trim() !== '') touched.push(index);
	}

	if (touched.length === 0) {
		return {
			value: value.slice(0, from) + BULLET_PREFIX + value.slice(from),
			selectionStart: from + BULLET_PREFIX.length,
			selectionEnd: from + BULLET_PREFIX.length
		};
	}

	const remove = touched.every((index) => hasBullet(lines[index].text));
	const edits = new Map<number, LineEdit>();
	for (const index of touched) {
		const edit = lineEdit(lines[index].text, remove);
		if (edit) edits.set(index, edit);
	}

	let output = '';
	const newStarts: number[] = [];
	for (let index = 0; index < lines.length; index += 1) {
		const line = lines[index];
		const edit = edits.get(index);
		newStarts.push(output.length);
		if (edit) {
			const after = remove ? edit.index + BULLET_PREFIX.length : edit.index;
			output += line.text.slice(0, edit.index) + (remove ? '' : BULLET_PREFIX) + line.text.slice(after);
		} else {
			output += line.text;
		}
		if (index < lines.length - 1) output += '\n';
	}

	const mapPosition = (position: number): number => {
		const index = lineIndexAt(lines, position);
		const line = lines[index];
		const edit = edits.get(index);
		const relative = position - line.start;
		if (!edit) return newStarts[index] + relative;
		const shifted = relative <= edit.index ? relative : relative + edit.delta;
		return Math.min(newStarts[index] + shifted, output.length);
	};

	const selectionStart = mapPosition(from);
	const selectionEnd = to > from ? mapPosition(to) : selectionStart;
	return { value: output, selectionStart, selectionEnd };
}
