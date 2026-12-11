import type { JsonValue } from '#lib/api/client.js';
import type { BackgroundId } from './appearance.js';
import type { ReaderSource } from './source.js';

export const FORMATS = ['epub', 'mobi', 'azw3', 'fb2', 'fbz', 'cbz', 'pdf'] as const;
export type ReaderFormat = (typeof FORMATS)[number];
export type ReflowableFormat = Exclude<ReaderFormat, 'pdf'>;

/** Marks a locator that anchors a standalone comment instead of text ink. */
export type NoteFlag = { note?: true };
export type CfiLocator = { type: 'cfi'; value: string } & NoteFlag;
export type NormalizedRect = { x: number; y: number; width: number; height: number };
export type PdfLocator = { type: 'pdf'; page: number; rects?: NormalizedRect[]; group?: string } & NoteFlag;
export type ReaderLocator = CfiLocator | PdfLocator;
export type HighlightStyle = 'highlight' | 'underline' | 'strikeout';

export interface Relocation {
	fraction: number;
	locator: ReaderLocator;
	chapter?: string;
	/** Per-section page numbers, reported only by paginated renderers. */
	page?: number;
	pageCount?: number;
}

/** Per-section page numbers within the section that holds the reading position. */
export interface PagePosition {
	page: number;
	pageCount: number;
}

export interface ReaderSelection extends Relocation {
	text: string;
	paragraphCount?: number;
}

export interface ReaderAnnotation {
	id: string;
	locator: ReaderLocator;
	color: string;
	style?: HighlightStyle;
	hasNote?: boolean;
	/** A standalone comment anchor: only the note marker paints, never text ink. */
	note?: boolean;
}

/** One piece of an annotation left after removing a newer range. */
export interface AnnotationFragment {
	locator: ReaderLocator;
	/** Exact text for reflow fragments; omitted when the caller keeps the row's text (PDF). */
	text?: string;
}

export type PdfLayout = 'single' | 'single-continuous' | 'split' | 'split-continuous';
export type PdfZoom = 'auto' | 'page-actual' | 'page-fit' | 'page-width' | number;

export interface ReaderSettings {
	font: 'serif' | 'sans-serif' | 'system';
	size: number;
	spacing: number;
	theme: 'light' | 'sepia' | 'dark';
	background?: BackgroundId;
	flow: 'paginated' | 'scrolled';
	reflowLayout?: PdfLayout;
	reflowZoom?: PdfZoom;
	pdfLayout?: PdfLayout;
	pdfZoom?: PdfZoom;
	pdfRotation?: 0 | 90 | 180 | 270;
}

export interface ReaderEvents {
	relocate: (location: Relocation) => void;
	selection: (selection: ReaderSelection | null) => void;
	activity: () => void;
	keyboard: (event: KeyboardEvent) => void;
	error: (error: unknown) => void;
}

export interface Reader {
	open(input: Blob | ReaderSource): Promise<void>;
	goTo(target: ReaderLocator | number): Promise<void>;
	previous(): Promise<void>;
	next(): Promise<void>;
	applySettings(settings: ReaderSettings): Promise<void>;
	addAnnotation(annotation: ReaderAnnotation): Promise<void>;
	removeAnnotation(annotation: ReaderAnnotation): Promise<void>;
	/**
	 * Splits `existing` into the pieces that do not intersect `cut`.
	 * - `null`: different section/page or no intersection, so leave `existing` untouched.
	 * - `[]`: `cut` fully covers `existing`.
	 * - `[fragment]`: partial overlap, so shrink `existing` to the fragment.
	 * - `[left, right]`: reflow only, so split `existing` into two rows.
	 */
	subtractAnnotation(existing: ReaderLocator, cut: ReaderLocator): Promise<AnnotationFragment[] | null>;
	destroy(): Promise<void>;
}

export interface Progress {
	book_file_id: number | null;
	source: string;
	locator: JsonValue;
	percentage: number;
	device: string;
	device_id: string;
	updated_at: string;
	rev: number;
}

export interface Highlight {
	id: string;
	book_id: number;
	book_file_id: number | null;
	locator: JsonValue;
	position: number;
	text: string;
	/** Comment body; empty on a plain mark. One colour serves the mark and its comment. */
	body_md: string;
	/** Comment image attachment: the `annotation_assets.sha256`; a comment holds at most one image. */
	asset_sha256?: string | null;
	color: string;
	style?: HighlightStyle;
	chapter: string | null;
	created_at: string;
	updated_at: string;
	deleted_at: string | null;
	rev: number;
}

/** Wire shape: comments landed later, so older rows may omit the body and the image entirely. */
export type HighlightPayload = Omit<Highlight, 'body_md' | 'asset_sha256'> & {
	body_md?: string | null;
	asset_sha256?: string | null;
};

/** Restores the internal `Highlight` invariants: a string body and a nullable image hash. */
export function normalizeHighlight(row: HighlightPayload): Highlight {
	return { ...row, body_md: row.body_md ?? '', asset_sha256: row.asset_sha256 ?? null };
}

export interface Bookmark {
	id: string;
	book_id: number;
	book_file_id: number | null;
	locator: JsonValue;
	position: number;
	label: string;
	chapter: string | null;
	created_at: string;
	updated_at: string;
	deleted_at: string | null;
	rev: number;
}

export interface BookState {
	user_book: unknown;
	progress: Progress | null;
	highlights: Highlight[];
	bookmarks: Bookmark[];
}

export interface Setting {
	key: string;
	value: JsonValue;
	updated_at: string;
	rev: number;
}

export function readerFormat(value: string): ReaderFormat | null {
	const normalized = value.toLowerCase();
	return FORMATS.find((format) => format === normalized) ?? null;
}

export function isCfiLocator(value: JsonValue): value is CfiLocator {
	return (
		typeof value === 'object' &&
		value !== null &&
		!Array.isArray(value) &&
		value.type === 'cfi' &&
		typeof value.value === 'string' &&
		value.value.startsWith('epubcfi(') &&
		value.value.length <= 16000
	);
}

export function isPdfLocator(value: JsonValue): value is PdfLocator {
	if (
		typeof value !== 'object' ||
		value === null ||
		Array.isArray(value) ||
		value.type !== 'pdf' ||
		typeof value.page !== 'number' ||
		!Number.isSafeInteger(value.page) ||
		value.page < 1
	) return false;
	if (value.group !== undefined && (typeof value.group !== 'string' || value.group.length < 1 || value.group.length > 64)) return false;
	if (value.rects === undefined) return true;
	return Array.isArray(value.rects) && value.rects.length <= 200 && value.rects.every((rect) => {
		if (typeof rect !== 'object' || rect === null || Array.isArray(rect)) return false;
		const { x, y, width, height } = rect;
		return (
			typeof x === 'number' && Number.isFinite(x) && x >= 0 && x <= 1 &&
			typeof y === 'number' && Number.isFinite(y) && y >= 0 && y <= 1 &&
			typeof width === 'number' && Number.isFinite(width) && width > 0 && x + width <= 1.00001 &&
			typeof height === 'number' && Number.isFinite(height) && height > 0 && y + height <= 1.00001
		);
	});
}

export function isLocatorForFormat(value: JsonValue, format: ReaderFormat): value is ReaderLocator {
	return format === 'pdf' ? isPdfLocator(value) : isCfiLocator(value);
}

/** True for a locator that anchors a standalone comment rather than a text mark. */
export function isNoteLocator(value: JsonValue): boolean {
	return typeof value === 'object' && value !== null && !Array.isArray(value) &&
		(value as { note?: unknown }).note === true;
}
