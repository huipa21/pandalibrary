import { marked, type Token, type Tokens } from 'marked';
import { decodeHTML } from 'entities';
import { buildMarks, foldText } from '#lib/bookview/highlights/highlights-model.js';
import * as m from '#lib/paraglide/messages.js';
import { noteBackground, resolveMarkColor } from '../../../annotations.js';
import type { ActiveAnnotation } from '../../../session/reader-controller.svelte.js';
import {
	isCfiLocator, isPdfLocator, type Highlight, type HighlightStyle, type NormalizedRect, type PageAnnotation
} from '../../../types.js';

interface EntryBase {
	id: string;
	page: number | null;
	y: number;
	rect?: NormalizedRect;
	createdAt: string;
	updatedAt: string;
	excerpt: string;
	commentExcerpt: string;
}

/** A highlight row, with or without a comment body. `rows` lists every row of a group. */
export type MarkEntry = EntryBase & {
	row: Highlight;
	rows?: Highlight[];
} & (
	| { kind: 'mark'; swatch: { kind: 'mark'; style: HighlightStyle; hex: string } }
	| { kind: 'comment'; swatch: { kind: 'comment'; hex: string } }
);

export type AnnotationEntry = MarkEntry | (EntryBase & {
	kind: 'text' | 'ink' | 'image';
	row: PageAnnotation;
	swatch: { kind: 'text' | 'ink' | 'image' };
});

/** Both mark kinds own a Highlight row; only page kinds may reach the page-annotation APIs. */
export function isMarkEntry(entry: AnnotationEntry): entry is MarkEntry {
	return entry.kind === 'mark' || entry.kind === 'comment';
}

/** Collapse whitespace and truncate by Unicode code point, including the ellipsis. */
export function excerpt(value: string, limit = 160): string {
	const text = value.replace(/\s+/gu, ' ').trim();
	const chars = Array.from(text);
	if (chars.length <= limit) return text;
	return `${chars.slice(0, Math.max(0, limit - 1)).join('').trimEnd()}…`;
}

/** The rectangles a page outline draws for one entry, or null when the entry has no page geometry.
 *  The PDF painter resolves rows directly (`MarksLayer.selectionOutline`); keep both rules in sync. */
export function entryRects(entry: AnnotationEntry): NormalizedRect[] | null {
	if (isMarkEntry(entry)) {
		return isPdfLocator(entry.row.locator) && entry.row.locator.rects?.length ? entry.row.locator.rects : null;
	}
	return entry.rect ? [entry.rect] : null;
}

/**
 * The annotation the PDF page follows: the selection stays while it is on the page, and otherwise the
 * nearest row by vertical offset wins. Reading order breaks ties, because `entries` is already sorted.
 */
export function followEntry(entries: readonly AnnotationEntry[], page: number, offset: number,
	current: ActiveAnnotation | null): ActiveAnnotation | null {
	const onPage = entries.filter((entry) => entry.page === page);
	if (!onPage.length) return current;
	if (current && onPage.some((entry) => entry.id === current.id)) return current;
	let nearest = onPage[0];
	for (const entry of onPage) {
		if (Math.abs(entry.y - offset) < Math.abs(nearest.y - offset)) nearest = entry;
	}
	return { id: nearest.id, kind: isMarkEntry(nearest) ? 'mark' : 'insert' };
}

function tokenText(tokens: readonly Token[]): string {
	let ignoredTag: string | null = null;
	return tokens.map((token) => {
		if (token.type === 'html') {
			if (token.block) return ' ';
			const tag = /^<\s*(\/?)\s*(script|style)\b/i.exec(token.raw);
			if (tag) {
				const name = tag[2].toLowerCase();
				if (tag[1] && ignoredTag === name) ignoredTag = null;
				else if (!tag[1] && !ignoredTag && !token.raw.endsWith('/>')) ignoredTag = name;
			}
			return !ignoredTag && /^<\s*br\b/i.test(token.raw) ? ' ' : '';
		}
		if (ignoredTag) return '';
		switch (token.type) {
			case 'def':
				return ' ';
			case 'space':
			case 'br':
			case 'hr':
				return ' ';
			case 'list':
				return ` ${(token.items as Tokens.ListItem[]).map((item) => tokenText(item.tokens)).join(' ')} `;
			case 'table': {
				const cells = [...(token.header as Tokens.TableCell[]), ...(token.rows as Tokens.TableCell[][]).flat()];
				return ` ${cells.map((cell) => tokenText(cell.tokens)).join(' ')} `;
			}
		}
		const nested = 'tokens' in token && Array.isArray(token.tokens) ? tokenText(token.tokens) : null;
		const text = nested ?? ('text' in token && typeof token.text === 'string'
			? token.type === 'text' ? decodeHTML(token.text) : token.text
			: '');
		return ['paragraph', 'heading', 'blockquote', 'code'].includes(token.type) ? ` ${text} ` : text;
	}).join('');
}

/** Extract text from Markdown tokens without interpreting untrusted HTML. */
export function markdownExcerpt(markdown: string): string {
	return excerpt(tokenText(marked.lexer(markdown)));
}

export function filterEntries(entries: readonly AnnotationEntry[], query: string): AnnotationEntry[] {
	const search = foldText(query.trim());
	if (!search) return [...entries];
	return entries.filter((entry) => {
		const content = isMarkEntry(entry)
			? `${entry.row.text}\n${entry.row.body_md}\n${tokenText(marked.lexer(entry.row.body_md))}`
			: entry.row.kind === 'text' ? entry.row.data.text : entry.excerpt;
		return foldText(content).includes(search);
	});
}

export function formatStamp(iso: string, now: Date, locale: string): string {
	const date = new Date(iso);
	if (!Number.isFinite(date.getTime())) return iso;
	if (date.getFullYear() !== now.getFullYear()) {
		return new Intl.DateTimeFormat(locale, { year: 'numeric', month: 'short', day: 'numeric' }).format(date);
	}
	const day = new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric' }).format(date);
	const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(date);
	return `${day} ${time}`;
}

export function buildAnnotationList(input: {
	highlights: readonly Highlight[];
	pageAnnotations: readonly PageAnnotation[];
	fileId: number;
	locatorType?: 'pdf' | 'cfi';
}) {
	const entries: AnnotationEntry[] = [];
	function add(entry: AnnotationEntry) {
		if (entry.row.book_file_id !== input.fileId) return;
		const compatible = input.locatorType === 'cfi'
			? isCfiLocator(entry.row.locator)
			: entry.page !== null;
		if (compatible) entries.push(entry);
	}
	for (const row of buildMarks(input.highlights)) {
		const locator = isPdfLocator(row.locator) ? row.locator : null;
		const rect = locator?.rects?.[0];
		const body = row.body_md;
		const fields = {
			id: row.id, row, rows: row.rows ?? [row], page: locator?.page ?? null, y: rect?.y ?? 0, rect,
			createdAt: row.created_at, updatedAt: row.updated_at, excerpt: excerpt(row.text),
			commentExcerpt: body
				? input.locatorType === 'cfi' ? excerpt(body) : markdownExcerpt(body)
				: ''
		};
		// One annotation is one entry: a body turns the mark into a comment entry, and its tint is the row colour.
		add(body.trim()
			? { ...fields, kind: 'comment', swatch: { kind: 'comment', hex: noteBackground(row.color) } }
			: { ...fields, kind: 'mark', swatch: { kind: 'mark', style: row.style ?? 'highlight', hex: resolveMarkColor(row.color) } });
	}
	for (const row of input.pageAnnotations) {
		if (row.deleted_at) continue;
		add({
			id: row.id, kind: row.kind, row, page: row.locator.type === 'pdf' ? row.locator.page : null, y: row.locator.rect.y,
			rect: row.locator.rect, createdAt: row.created_at, updatedAt: row.updated_at,
			excerpt: row.kind === 'text' ? excerpt(row.data.text)
				: row.kind === 'ink' ? m['pv10.drawing']() : m['pv10.image'](),
			commentExcerpt: '', swatch: { kind: row.kind }
		});
	}
	const compare = (a: AnnotationEntry, b: AnnotationEntry) =>
		(a.page ?? Infinity) - (b.page ?? Infinity) || a.y - b.y ||
		a.createdAt.localeCompare(b.createdAt) || a.id.localeCompare(b.id);
	entries.sort(input.locatorType === 'cfi'
		? (a, b) => a.row.position - b.row.position || compare(a, b)
		: compare);
	return { entries, count: entries.length };
}
