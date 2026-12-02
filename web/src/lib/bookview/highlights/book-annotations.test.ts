import { describe, expect, it } from 'vitest';
import type { Book } from '#lib/catalog/types.js';
import type { BookState, Highlight, Note, PageAnnotation } from '#lib/reader/types.js';
import { filterBookAnnotations, otherBookAnnotations } from './book-annotations.js';
import type { AnnotationType } from './highlights-model.js';
import { markStats } from './highlights-model.js';

const book: Book = {
	owner_id: null, visibility: 'library', can_manage_visibility: false,
	id: 7, library_id: 1, title: 'Book', sort_title: 'Book', subtitle: null, description: null,
	language: null, publisher: null, published_date: null, page_count: null, cover_url: null, cover_source: null,
	authors: [], series: null, tags: [], identifiers: [], files: [], genres: [], moods: [], age_rating: null, content_rating: null, ratings: [], field_sources: [], created_at: '', updated_at: ''
};
const created_at = '2026-11-01T10:00:00Z';
const common = { book_id: 7, created_at, updated_at: created_at, deleted_at: null, rev: 1 };
const highlight: Highlight = {
	...common, id: 'h', book_file_id: 70, locator: {}, position: 0.1, text: 'Passage', color: 'yellow', chapter: null
};
const note: Note = { ...common, id: 'note', highlight_id: null, body_md: 'Café note' };
const text: PageAnnotation = {
	...common, id: 'text', book_file_id: 70, locator: { type: 'pdf', page: 1, rect: { x: 0, y: 0, width: 1, height: 1 } },
	position: 0.5, kind: 'text', data: { text: 'Inserted text', color: '#112233', size: 0.02 }
};
const state: BookState = {
	user_book: null, progress: null, bookmarks: [], highlights: [highlight],
	notes: [note, { ...note, id: 'attached', highlight_id: 'h' }],
	page_annotations: [
		text,
		{ ...text, id: 'ink', kind: 'ink', data: { color: '#112233', width: 0.01, strokes: [[0, 0, 1, 1]] } },
		{ ...text, id: 'image', kind: 'image', data: { asset: 'a'.repeat(64), media_type: 'image/png', width: 10, height: 10 } }
	]
};
const filter = { query: '', types: new Set<AnnotationType>(), sort: 'reading' as const };

describe('other book annotations', () => {
	it('carries only page annotations without exposing legacy notes or repeating attached comments', () => {
		const entries = otherBookAnnotations(book, state);
		expect(entries.map((entry) => entry.kind)).toEqual(['text', 'ink', 'image']);
		expect(entries.find((entry) => entry.kind === 'ink')?.data?.strokes).toEqual([[0, 0, 1, 1]]);
		const stats = markStats([], new Date(created_at), [{ id: 70, format: 'pdf' }], entries);
		expect(stats.total).toBe(3);
		expect(stats.weeks.reduce((sum, week) => sum + week.count, 0)).toBe(3);
		expect(stats.byFormat).toContainEqual({ format: 'pdf', count: 3 });
	});

	it('excludes deleted and foreign-book entries', () => {
		const entries = otherBookAnnotations(book, {
			...state,
			notes: [{ ...note, book_id: 8 }, { ...note, deleted_at: created_at }],
			page_annotations: [{ ...text, book_id: 8 }, { ...text, deleted_at: created_at }]
		});
		expect(entries).toEqual([]);
	});

	it('applies type and text filters consistently', () => {
		const entries = otherBookAnnotations(book, state);
		expect(filterBookAnnotations(entries, { ...filter, types: new Set(['comment']) })).toEqual([]);
		// Position ties fall back to created_at then id, so the reading sort yields image, ink, text.
		expect(filterBookAnnotations(entries, { ...filter, types: new Set(['inserts']) }).map((row) => row.id)).toEqual(['image', 'ink', 'text']);
		expect(filterBookAnnotations(entries, filter)).toHaveLength(3);
		// Comment bodies are no longer part of this list, so their text is not searchable here.
		expect(filterBookAnnotations(entries, { ...filter, query: 'cafe' })).toEqual([]);
		// Inserted page text is searchable through the entry content, not just comment bodies.
		expect(filterBookAnnotations(entries, { ...filter, query: 'inserted' }).map((row) => row.id)).toEqual(['text']);
		expect(filterBookAnnotations(entries, { ...filter, query: 'missing' })).toEqual([]);
		expect(filterBookAnnotations(entries, filter).at(-1)?.position).toBe(0.5);
		const newer = { ...entries[0], id: 'newer', created_at: '2026-11-02T10:00:00Z' };
		expect(filterBookAnnotations([...entries, newer], { ...filter, sort: 'newest' })[0].id).toBe('newer');
	});
});
