import { v7 as uuidv7 } from 'uuid';
import type { JsonValue } from '#lib/api/client.js';
import type { Mutation } from './api.js';
import {
	isCfiLocator, isLocatorForFormat, isPdfLocator, type Highlight, type HighlightStyle, type Note, type ReaderAnnotation, type ReaderFormat, type ReaderSelection
} from './types.js';

export type { HighlightStyle } from './types.js';

/** Sticky-note tints. `yellow` is the default for a freshly created comment. */
export const NOTE_COLORS = [
	'yellow', 'green', 'blue', 'pink', 'orange', 'purple', 'red', 'teal', 'lime', 'gray',
	'cyan', 'indigo', 'rose', 'brown', 'slate', 'black'
] as const;
export type NoteColor = (typeof NOTE_COLORS)[number];
export const NOTE_HEX: Record<NoteColor, string> = {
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
};
export const DEFAULT_NOTE_COLOR: NoteColor = 'yellow';

/** One palette for notes and highlight marks, so a comment and its mark share a hue. */
export const HIGHLIGHT_COLORS = NOTE_COLORS;
export type HighlightColor = NoteColor;
/** Saturated mark ink matching the same sixteen names; note tints live in `NOTE_HEX`. */
export const HIGHLIGHT_HEX: Record<HighlightColor, string> = {
	yellow: '#facc15',
	green: '#4ade80',
	blue: '#60a5fa',
	pink: '#f472b6',
	orange: '#fb923c',
	purple: '#a78bfa',
	red: '#ef4444',
	teal: '#14b8a6',
	lime: '#84cc16',
	gray: '#9ca3af',
	cyan: '#22d3ee',
	indigo: '#818cf8',
	rose: '#fda4af',
	brown: '#a16207',
	slate: '#4b5563',
	black: '#000000'
};

export type MarkColor = string;
/** Strikethrough has no colour picker: it always paints this ink. */
export const STRIKEOUT_INK = '#000000';
/**
 * Palette order for the colour pickers. Every picker colour is a `HIGHLIGHT_COLORS` name, so a
 * stored name and its saturated hex select the same swatch and a comment never forces one hue.
 */
export const MARK_PRESETS = [
	{ value: 'yellow', name: 'rp3.yellow' },
	{ value: 'orange', name: 'rp3.orange' },
	{ value: 'red', name: 'rp3.red' },
	{ value: 'pink', name: 'rp3.pink' },
	{ value: 'purple', name: 'rp3.purple' },
	{ value: 'blue', name: 'rp3.blue' },
	{ value: 'cyan', name: 'rp3.cyan' },
	{ value: 'green', name: 'rp3.green' },
	{ value: 'lime', name: 'rp3.lime' },
	{ value: 'teal', name: 'rp3.teal' },
	{ value: 'indigo', name: 'rp3.indigo' },
	{ value: 'rose', name: 'rp3.rose' },
	{ value: 'brown', name: 'rp3.brown' },
	{ value: 'gray', name: 'rp3.gray' },
	{ value: 'slate', name: 'rp3.slate' },
	{ value: 'black', name: 'rp3.black' }
] as const;

const HEX_COLOR = /^#[\da-f]{6}$/i;

export function isNoteColor(value: unknown): value is NoteColor {
	return NOTE_COLORS.some((color) => color === value);
}

/** Preset name stored on the note; unknown values fall back to the default tint. */
export function noteColor(value?: string | null): NoteColor {
	const color = (value ?? '').toLowerCase();
	return isNoteColor(color) ? color : DEFAULT_NOTE_COLOR;
}

export function noteBackground(value: string | null | undefined): string {
	const color = noteColor(value);
	return NOTE_HEX[color];
}

/**
 * Pastel tint for a comment card, comment marker or swatch of the same colour name. A legacy preset
 * hex resolves through `canonicalColor`, so an old mark's marker matches the hue its ink paints; any
 * other unknown value keeps the default tint.
 */
export function tintFor(value: string | null | undefined): string {
	return NOTE_HEX[noteColor(canonicalColor(value ?? ''))];
}

/**
 * Identity of one comment: the part highlights of a multi-page PDF selection share
 * their group key, every other highlight is its own group.
 */
export function markGroup(row: Highlight): string {
	const locator = row.locator;
	if (isPdfLocator(locator) && typeof locator.group === 'string' && locator.group) return locator.group;
	return row.id;
}

/**
 * True when two locators anchor the same reflow range. Only CFI ranges identify a mark
 * one-to-one: a multi-page PDF selection is split into per-part rows that share a group id, so
 * re-marking one of their ranges must stay an update on that row rather than a merge.
 */
export function sameReflowRange(a: JsonValue, b: JsonValue): boolean {
	return isCfiLocator(a) && isCfiLocator(b) && a.value === b.value;
}

export function isMarkColor(value: unknown): value is MarkColor {
	return typeof value === 'string' &&
		(HEX_COLOR.test(value) || HIGHLIGHT_COLORS.some((color) => color === value));
}

export function isHighlightStyle(value: unknown): value is HighlightStyle {
	return value === 'highlight' || value === 'underline' || value === 'strikeout';
}

export function highlightColor(value: string): MarkColor {
	return isMarkColor(value) ? value.toLowerCase() : 'yellow';
}

/**
 * Preset hexes stored before the palette was unified, each mapped onto the palette name whose
 * hue replaced it. Read-time only: stored rows and migrations keep their original hex.
 */
const LEGACY_MARK_HEX: Record<string, HighlightColor> = {
	'#f87171': 'red',
	'#a3e635': 'lime',
	'#2dd4bf': 'teal'
};

/**
 * Palette name for a stored mark colour: a legacy preset hex becomes the name that replaced it,
 * so an old mark groups, filters and paints like a mark stored with the name. Every other value,
 * including arbitrary custom hexes and palette names, passes through unchanged.
 */
export function canonicalColor(value: string): MarkColor {
	return LEGACY_MARK_HEX[(value ?? '').toLowerCase()] ?? value;
}

export function resolveMarkColor(value: string): string {
	const color = highlightColor(canonicalColor(value));
	const named = HIGHLIGHT_COLORS.find((candidate) => candidate === color);
	return named ? HIGHLIGHT_HEX[named] : color;
}

export function markInk(hex: string, tone: 'light' | 'dark'): string {
	const color = resolveMarkColor(hex);
	if (tone !== 'dark') return color;
	const channels = [1, 3, 5].map((offset) => {
		const channel = parseInt(color.slice(offset, offset + 2), 16) / 255;
		return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
	});
	const luminance = 0.2126 * channels[0] + 0.7152 * channels[1] + 0.0722 * channels[2];
	return luminance < 0.2 ? '#e5e7eb' : color;
}

function bytes(value: string): number {
	return new TextEncoder().encode(value).length;
}

/** The backend rejects a chapter title above 512 bytes (`internal/reading/service.go`). */
const CHAPTER_MAX_BYTES = 512;

/** Truncates on a code-point boundary so a multi-byte character is never split. */
export function chapterTitle(value: string | null | undefined): string | null {
	const trimmed = value?.trim();
	if (!trimmed) return null;
	if (bytes(trimmed) <= CHAPTER_MAX_BYTES) return trimmed;
	let end = 0;
	let used = 0;
	for (const point of trimmed) {
		const size = bytes(point);
		if (used + size > CHAPTER_MAX_BYTES) break;
		used += size;
		end += point.length;
	}
	return end ? trimmed.slice(0, end).trimEnd() || null : null;
}

export function annotationForReader(
	highlight: Highlight,
	fileId: number,
	format: ReaderFormat,
	notes: readonly Note[] = []
): ReaderAnnotation | null {
	if (highlight.book_file_id !== fileId || !isLocatorForFormat(highlight.locator, format)) return null;
	return {
		id: highlight.id, locator: highlight.locator, color: highlight.color,
		style: highlight.style ?? 'highlight',
		hasNote: notes.some((note) => note.highlight_id === highlight.id && !note.deleted_at && !!note.body_md.trim())
	};
}

export function makeHighlight(
	bookId: number,
	fileId: number,
	selection: ReaderSelection,
	color: MarkColor,
	existing?: Highlight,
	style: HighlightStyle = existing?.style ?? 'highlight'
): Mutation {
	if (!isMarkColor(color)) throw new Error('Invalid highlight color.');
	if (
		bytes(selection.text) > 32 * 1024 ||
		bytes(JSON.stringify(selection.locator)) > 16 * 1024 ||
		!isHighlightStyle(style) ||
		!Number.isFinite(selection.fraction) ||
		selection.fraction < 0 ||
		selection.fraction > 1
	) throw new Error('Highlight exceeds the server limits.');
	return {
		entity: 'highlights',
		id: existing?.id ?? uuidv7(),
		op: 'upsert',
		updated_at: Date.now(),
		data: {
			book_id: bookId,
			book_file_id: fileId,
			locator: selection.locator,
			position: selection.fraction,
			text: selection.text,
			color: color.toLowerCase(),
			style,
			chapter: chapterTitle(selection.chapter || existing?.chapter)
		}
	};
}

export function makeNote(bookId: number, body: string, highlightId: string, id = uuidv7(), color: string = DEFAULT_NOTE_COLOR): Mutation {
	if (!highlightId) throw new Error('A comment must be attached to a highlight.');
	if (bytes(body) > 64 * 1024) throw new Error('Note exceeds the server limit.');
	const normalized = color.toLowerCase();
	if (!isMarkColor(normalized) && !isNoteColor(normalized)) throw new Error('Invalid note color.');
	return {
		entity: 'notes',
		id,
		op: 'upsert',
		updated_at: Date.now(),
		data: { book_id: bookId, highlight_id: highlightId, body_md: body, color: normalized }
	};
}

export function deleteAnnotation(entity: 'highlights' | 'notes', id: string): Mutation {
	return { entity, id, op: 'delete', data: {}, updated_at: Date.now() };
}
