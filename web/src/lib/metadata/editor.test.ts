import { describe, expect, it } from 'vitest';
import type { JsonValue } from '#lib/api/client.js';
import type { Book } from '#lib/catalog/types.js';
import {
	buildManualPatch,
	copyCandidateField,
	createDraft,
	identifierValue,
	InvalidMetadataDraftError,
	metadataDirty,
	restoreField,
	type MetadataDraft,
	type MetadataPatch,
	withIdentifier
} from './editor.js';
import { InvalidTagsError } from './tags.js';
import { MERGE_FIELDS, type Candidate } from './types.js';

const book: Book = {
	id: 1, library_id: 1, owner_id: null, visibility: 'library', can_manage_visibility: false,
	title: 'Current', sort_title: 'Current', subtitle: 'Subtitle', description: 'Description',
	language: 'en', publisher: 'Publisher', published_date: '2020-05', page_count: 100,
	cover_url: '/cover', cover_source: 'upload',
	authors: [
		{ id: 2, name: 'Second', role: 'translator', position: 1 },
		{ id: 1, name: 'First', role: 'author', position: 0 }
	],
	series: { id: 3, name: 'Saga', index: null, total: null }, tags: [{ id: 4, name: 'Fantasy' }],
	genres: ['Literary'], moods: [], age_rating: 12, content_rating: 'teen',
	ratings: [{ provider: 'neodb', rating: 3.5, count: 4 }],
	identifiers: [{ scheme: 'isbn13', value: '9780000000001' }],
	files: [], field_sources: [], created_at: '', updated_at: ''
};

const candidate: Candidate = {
	provider: 'openlibrary', reference: '/works/OL1W', title: 'Candidate', subtitle: null,
	description: 'Candidate description', language: null, publisher: 'New publisher',
	published_date: '2024', page_count: 321, authors: [{ name: 'Editor', role: 'editor' }],
	series: { name: 'New series', index: 2.5, total: null }, tags: ['Epic'],
	genres: ['Fiction'], moods: ['dark'], age_rating: 16, content_rating: 'mature', rating: 4, rating_count: 10,
	identifiers: [{ scheme: 'doi', value: '10.123/test' }], cover_url: 'https://example.org/cover'
};

function patch(overrides: Partial<MetadataDraft>): MetadataPatch {
	return buildManualPatch(book, { ...createDraft(book), ...overrides }, {});
}

describe('metadata editor drafts', () => {
	it('preserves existing author order, roles, nullable series index, and identifiers without sharing arrays', () => {
		const draft = createDraft(book);
		expect(draft.authors).toEqual([{ name: 'First', role: 'author' }, { name: 'Second', role: 'translator' }]);
		expect(draft.series).toEqual({ name: 'Saga', index: '', total: '' });
		expect(draft.identifiers).toEqual(book.identifiers);
		draft.tags.push('New');
		draft.authors.pop();
		draft.identifiers.pop();
		expect(book.tags).toHaveLength(1);
		expect(book.authors).toHaveLength(2);
		expect(book.identifiers).toHaveLength(1);
		expect(patch({ title: 'Changed' })).toEqual({ title: 'Changed' });
	});

	it('reads the original title into the draft and treats a missing value as empty', () => {
		expect(createDraft({ ...book, original_title: null }).original_title).toBe('');
		expect(createDraft({ ...book, original_title: 'Original' }).original_title).toBe('Original');
	});

	it('patches a changed original title but stays clean for reverted or whitespace-only edits', () => {
		expect(patch({ original_title: 'Original' })).toEqual({ original_title: 'Original' });
		expect(patch({ original_title: '  ' })).toEqual({});
		const withTitle = { ...book, original_title: 'Original' };
		expect(buildManualPatch(withTitle, { ...createDraft(withTitle), original_title: ' Original ' }, {}))
			.toEqual({});
		expect(buildManualPatch(withTitle, { ...createDraft(withTitle), original_title: 'Revised' }, {}))
			.toEqual({ original_title: 'Revised' });
	});

	it('clears the original title with an explicit null', () => {
		const withTitle = { ...book, original_title: 'Original' };
		expect(buildManualPatch(withTitle, { ...createDraft(withTitle), original_title: '' }, {}))
			.toEqual({ original_title: null });
	});

	it('copies candidate values into editable fields and restores only that field', () => {
		const source = {
			...candidate,
			authors: [...candidate.authors],
			tags: [...candidate.tags],
			identifiers: [...candidate.identifiers]
		};
		const original = createDraft(book);
		let draft = original;
		for (const field of MERGE_FIELDS) draft = copyCandidateField(draft, source, field);
		expect(draft).toMatchObject({
			title: 'Candidate', subtitle: '', language: '', page_count: '321',
			series: { name: 'New series', index: '2.5', total: '' }, authors: candidate.authors,
			tags: candidate.tags, identifiers: candidate.identifiers
		});
		expect(original).toEqual(createDraft(book));
		expect(draft).not.toHaveProperty('cover');
		expect(copyCandidateField(draft, candidate, 'cover')).toBe(draft);
		expect(restoreField(draft, book, 'cover')).toBe(draft);
		expect(restoreField(draft, book, 'authors').authors).toEqual(original.authors);
		expect(restoreField(draft, book, 'series').series).toEqual({ name: 'Saga', index: '', total: '' });
		expect(restoreField(draft, book, 'title')).toEqual({ ...draft, title: 'Current' });
		expect(copyCandidateField(draft, { ...source, page_count: null }, 'page_count').page_count).toBe('');
		expect(copyCandidateField(draft, { ...source, series: null }, 'series').series).toEqual({ name: '', index: '', total: '' });
		draft.authors.pop();
		draft.tags.pop();
		draft.identifiers.pop();
		expect(source.authors).toHaveLength(1);
		expect(source.tags).toHaveLength(1);
		expect(source.identifiers).toHaveLength(1);
	});

	it('omits unchanged and selected fields, even if a selected draft value is invalid', () => {
		expect(buildManualPatch(book, createDraft(book), {})).toEqual({});
		const result = buildManualPatch(book, {
			...createDraft(book), title: '', page_count: 'NaN', tags: [' Epic '], subtitle: '',
			authors: [{ name: '', role: 'unknown' }]
		}, { title: candidate, page_count: candidate, authors: candidate });
		expect(result).toEqual({ subtitle: null, tags: ['Epic'] });
		const json: JsonValue = result;
		expect(json).toEqual(result);
	});

	it('sends optional clears as null and array clears as explicit empty arrays', () => {
		expect(patch({
			subtitle: '', description: '  ', language: '', publisher: '', published_date: '',
			page_count: '', series: { name: '', index: '', total: '' }, authors: [], tags: [], identifiers: []
		})).toEqual({
			subtitle: null, description: null, language: null, publisher: null, published_date: null,
			page_count: null, series: null, authors: [], tags: [], identifiers: []
		});
	});

	it('uses backend whitespace trimming for draft fields without trimming BOM characters', () => {
		expect(patch({ title: '\u0085 Revised \u3000', page_count: '\u0085 123 \u3000', subtitle: '\ufeff' }))
			.toEqual({ title: 'Revised', page_count: 123, subtitle: '\ufeff' });
	});

	it('keeps edited authors in order with their roles and keeps a nullable series index', () => {
		expect(patch({
			authors: [{ name: ' First revised ', role: 'author' }, { name: 'Second', role: 'translator' }],
			series: { name: 'Changed saga', index: '', total: '' },
			identifiers: [{ scheme: 'isbn13', value: ' 9780000000002 ' }]
		})).toEqual({
			authors: [{ name: 'First revised', role: 'author' }, { name: 'Second', role: 'translator' }],
			series: { name: 'Changed saga', index: null, total: null },
			identifiers: [{ scheme: 'isbn13', value: '9780000000002' }]
		});
	});

	it.each(['0', '-1', '1.5', 'Infinity', 'NaN', '1e3', '0x10', '9007199254740992'])(
		'rejects invalid page count %s', (page_count) => {
			expect(() => patch({ page_count })).toThrow(InvalidMetadataDraftError);
			expect(() => patch({ page_count })).toThrow('page_count');
		}
	);

	it('accepts positive safe integer page counts and nonnegative decimal series indexes', () => {
		expect(patch({ page_count: ' 123 ', series: { name: 'Saga', index: '2.5', total: '' } }))
			.toEqual({ page_count: 123, series: { name: 'Saga', index: 2.5, total: null } });
		expect(patch({ page_count: String(Number.MAX_SAFE_INTEGER) }).page_count).toBe(Number.MAX_SAFE_INTEGER);
		expect(patch({ series: { name: 'Saga', index: '0', total: '' } }).series).toEqual({ name: 'Saga', index: 0, total: null });
		expect(patch({ page_count: '0100', title: ' Current ' })).toEqual({});
	});

	it.each(['-1', 'Infinity', 'NaN', '1e309', '0x10', '1.2.3'])('rejects invalid series index %s', (index) => {
		expect(() => patch({ series: { name: 'Saga', index, total: '' } })).toThrow('series');
	});

	it('rejects missing title, series name with index, invalid dates, associations and tags', () => {
		expect(() => patch({ title: '  ' })).toThrow('title');
		expect(() => patch({ series: { name: '', index: '1', total: '' } })).toThrow('series');
		expect(() => patch({ published_date: '2023-02-29' })).toThrow('published_date');
		expect(patch({ published_date: '2024-02-29' })).toEqual({ published_date: '2024-02-29' });
		expect(() => patch({ authors: [{ name: '', role: 'author' }] })).toThrow('authors');
		expect(() => patch({ authors: [{ name: 'Name', role: 'unknown' }] })).toThrow('authors');
		expect(() => patch({ identifiers: [{ scheme: 'unknown', value: 'x' }] })).toThrow('identifiers');
		expect(() => patch({ identifiers: [{ scheme: 'doi', value: '' }] })).toThrow('identifiers');
		expect(() => patch({ tags: ['Fantasy', ' fantasy '] })).toThrow(InvalidTagsError);
	});

	it('edits genres, moods, age and content ratings and series totals as manual fields', () => {
		const draft = createDraft(book);
		expect(draft).toMatchObject({ genres: ['Literary'], moods: [], age_rating: '12', content_rating: 'teen' });
		expect(patch({
			genres: [' Literary ', 'Mystery'], moods: ['Dark'], age_rating: '', content_rating: 'adult',
			series: { name: 'Saga', index: '', total: ' 7 ' }
		})).toEqual({
			genres: ['Literary', 'Mystery'], moods: ['Dark'], age_rating: null, content_rating: 'adult',
			series: { name: 'Saga', index: null, total: 7 }
		});
		expect(patch({ genres: ['Literary'], age_rating: '12', content_rating: 'teen' })).toEqual({});
		expect(() => patch({ genres: ['A', 'a'] })).toThrow('genres');
		expect(() => patch({ moods: [''] })).toThrow('moods');
		expect(() => patch({ age_rating: '22' })).toThrow('age_rating');
		expect(() => patch({ age_rating: '1.5' })).toThrow('age_rating');
		expect(() => patch({ content_rating: 'violent' })).toThrow('content_rating');
		expect(() => patch({ series: { name: 'Saga', index: '', total: '0' } })).toThrow('series');
		expect(() => patch({ series: { name: '', index: '', total: '3' } })).toThrow('series');
		expect(patch({ identifiers: [{ scheme: 'goodreads', value: '123' }] })).toEqual({ identifiers: [{ scheme: 'goodreads', value: '123' }] });
	});

	it('copies one provider rating without touching other providers and never patches ratings manually', () => {
		const draft = copyCandidateField(createDraft(book), candidate, 'ratings');
		expect(draft.ratings).toEqual([
			{ provider: 'neodb', rating: 3.5, count: 4 },
			{ provider: 'openlibrary', rating: 4, count: 10 }
		]);
		expect(buildManualPatch(book, draft, {})).toEqual({});
		expect(restoreField(draft, book, 'ratings').ratings).toEqual(book.ratings);
		const copied = copyCandidateField(copyCandidateField(draft, candidate, 'age_rating'), candidate, 'content_rating');
		expect(copied).toMatchObject({ age_rating: '16', content_rating: 'mature' });
	});

	it('edits the first identifier of a scheme through the ISBN shortcuts', () => {
		const draft = createDraft(book);
		expect(identifierValue(draft, 'isbn13')).toBe('9780000000001');
		expect(identifierValue(draft, 'isbn10')).toBe('');
		expect(withIdentifier(draft, 'isbn10', '0000000001').identifiers).toEqual([
			{ scheme: 'isbn13', value: '9780000000001' }, { scheme: 'isbn10', value: '0000000001' }
		]);
		expect(withIdentifier(draft, 'isbn13', '').identifiers).toEqual([]);
		expect(withIdentifier(draft, 'isbn10', '')).toBe(draft);
	});

	it('detects manual changes, invalid drafts and provider selections without throwing', () => {
		const draft = createDraft(book);
		expect(metadataDirty(book, draft, {})).toBe(false);
		expect(metadataDirty(book, { ...draft, title: 'Changed' }, {})).toBe(true);
		expect(metadataDirty(book, { ...draft, page_count: 'NaN' }, {})).toBe(true);
		expect(metadataDirty(book, { ...draft, tags: [''] }, {})).toBe(true);
		expect(metadataDirty(book, draft, { cover: candidate })).toBe(true);
		expect(metadataDirty(book, draft, { title: candidate })).toBe(true);
		expect(metadataDirty(book, draft, { title: undefined })).toBe(false);
	});

	it('treats normalized no-op values and reverted associations as clean', () => {
		const draft = createDraft(book);
		draft.title = ' Current ';
		draft.subtitle = ' Subtitle ';
		draft.page_count = '0100';
		draft.age_rating = '012';
		draft.authors = draft.authors.map((person, index) => index === 0 ? { ...person, name: ' First ' } : person);
		draft.identifiers = draft.identifiers.map((identifier, index) =>
			index === 0 ? { ...identifier, value: ' 9780000000001 ' } : identifier);
		draft.series.name = ' Saga ';
		draft.tags = [' Fantasy '];
		draft.genres = [' Literary '];
		expect(metadataDirty(book, draft, {})).toBe(false);
		expect(buildManualPatch(book, draft, {})).toEqual({});

		draft.authors.reverse();
		expect(metadataDirty(book, draft, {})).toBe(true);
		draft.authors.reverse();
		draft.identifiers.push({ scheme: 'doi', value: '10.123/test' });
		expect(metadataDirty(book, draft, {})).toBe(true);
		draft.identifiers.pop();
		expect(metadataDirty(book, draft, {})).toBe(false);
	});

	it('rethrows unexpected errors instead of reporting a dirty draft', () => {
		const draft = createDraft(book);
		const unexpected = new Error('Unexpected draft access failure');
		Object.defineProperty(draft, 'title', { get() { throw unexpected; } });
		expect(() => metadataDirty(book, draft, {})).toThrow(unexpected);
	});
});
