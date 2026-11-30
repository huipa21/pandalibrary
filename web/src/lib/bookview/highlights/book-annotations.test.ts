import { describe, expect, it } from 'vitest';
import type { Book } from '#lib/catalog/types.js';
import type { BookState, Highlight, Note, PageAnnotation } from '#lib/reader/types.js';
import type { WordbookEntry } from '#lib/wordbooks/api.js';
import type { Review } from '../reviews-api.js';
import { filterBookAnnotations, otherBookAnnotations, wordBookAnnotations } from './book-annotations.js';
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
const review: Review = { id: 1, book_id: 7, body: 'Review', author: { id: 1, display_name: 'Reader' }, created_at, updated_at: created_at, mine: true };
const state: BookState = {
	user_book: null, progress: null, bookmarks: [], highlights: [highlight],
	notes: [note, { ...note, id: 'attached', highlight_id: 'h' }, { ...note, id: 'orphan', highlight_id: 'gone' }],
	page_annotations: [
		text,
		{ ...text, id: 'ink', kind: 'ink', data: { color: '#112233', width: 0.01, strokes: [[0, 0, 1, 1]] } },
		{ ...text, id: 'image', kind: 'image', data: { asset: 'a'.repeat(64), media_type: 'image/png', width: 10, height: 10 } }
	]
};
const filter = { query: '', kind: '', colors: new Set<string>(), styles: new Set<string>(), notesOnly: false, sort: 'reading' as const };
const wordSource = {
	book_id: 7, book_file_id: 70, book_title: 'Book',
	locator: { type: 'pdf', page: 1 }, fraction: 0.3, chapter: 'Chapter One'
};
const wordEntries: WordbookEntry[] = [
	{
		id: 1, wordbook_id: 9, kind: 'word', text: 'Café word', definition: 'Coffee', note: '',
		dictionary_entries: [], source: wordSource, created_at, updated_at: created_at
	},
	{
		id: 2, wordbook_id: 9, kind: 'passage', text: 'A passage', definition: '', note: 'Personal note',
		dictionary_entries: [], source: { ...wordSource, book_file_id: null }, created_at, updated_at: created_at
	},
	{
		id: 3, wordbook_id: 9, kind: 'word', text: 'Foreign word', definition: '', note: '',
		dictionary_entries: [], source: { ...wordSource, book_id: 8 }, created_at, updated_at: created_at
	}
];

describe('other book annotations', () => {
	it('includes reviews, orphan comments and inserts without exposing legacy notes or repeating attached comments', () => {
		const entries = otherBookAnnotations(book, state, review);
		expect(entries.map((entry) => entry.kind)).toEqual(['comment', 'text', 'ink', 'image', 'review']);
		expect(entries.find((entry) => entry.kind === 'ink')?.data?.strokes).toEqual([[0, 0, 1, 1]]);
		const stats = markStats([], new Date(created_at), [{ id: 70, format: 'pdf' }], entries);
		expect(stats.total).toBe(5);
		expect(stats.weeks.reduce((sum, week) => sum + week.count, 0)).toBe(5);
		expect(stats.byFormat).toContainEqual({ format: 'pdf', count: 3 });
	});

	it('excludes deleted and foreign-book entries and reviews', () => {
		const entries = otherBookAnnotations(book, {
			...state,
			notes: [{ ...note, book_id: 8 }, { ...note, deleted_at: created_at }],
			page_annotations: [{ ...text, book_id: 8 }, { ...text, deleted_at: created_at }]
		}, { ...review, book_id: 8 });
		expect(entries).toEqual([]);
	});

	it('joins saved words as annotations and filters them with the annotation controls', () => {
		const entries = wordBookAnnotations(book, wordEntries);
		expect(entries.map((entry) => entry.id)).toEqual(['word:1', 'word:2']);
		expect(entries.map((entry) => entry.kind)).toEqual(['word', 'passage']);
		expect(entries[0].content).toContain('Coffee');
		expect(entries[0].position).toBe(0.3);
		expect(filterBookAnnotations(entries, { ...filter, kind: 'word' }).map((entry) => entry.id)).toEqual(['word:1']);
		expect(filterBookAnnotations(entries, { ...filter, query: 'coffee' }).map((entry) => entry.id)).toEqual(['word:1']);
		expect(filterBookAnnotations(entries, { ...filter, notesOnly: true }).map((entry) => entry.id)).toEqual(['word:2']);
		expect(filterBookAnnotations(entries, { ...filter, colors: new Set(['yellow']) })).toEqual([]);
		const stats = markStats([], new Date(created_at), [{ id: 70, format: 'pdf' }], entries);
		expect(stats.total).toBe(2);
	});

	it('applies type, text, notes and mark-only filters consistently', () => {
		const entries = otherBookAnnotations(book, state, review);
		expect(filterBookAnnotations(entries, { ...filter, kind: 'ink' }).map((row) => row.id)).toEqual(['ink']);
		expect(filterBookAnnotations(entries, { ...filter, query: 'cafe', kind: 'comment' }).map((row) => row.id)).toEqual(['orphan']);
		expect(filterBookAnnotations(entries, { ...filter, notesOnly: true })).toHaveLength(1);
		expect(filterBookAnnotations(entries, { ...filter, colors: new Set(['yellow']) })).toEqual([]);
		expect(filterBookAnnotations(entries, { ...filter, styles: new Set(['underline']) })).toEqual([]);
		expect(filterBookAnnotations(entries, { ...filter, query: 'missing' })).toEqual([]);
		expect(filterBookAnnotations(entries, filter).at(-1)?.position).toBe(0.5);
		const newer = { ...entries[0], id: 'newer', created_at: '2026-11-02T10:00:00Z' };
		expect(filterBookAnnotations([...entries, newer], { ...filter, sort: 'newest' })[0].id).toBe('newer');
	});
});
