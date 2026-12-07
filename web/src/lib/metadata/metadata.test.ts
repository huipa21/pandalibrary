import en from '../../../messages/en.json';
import zh from '../../../messages/zh.json';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import type { Book } from '#lib/catalog/types.js';
import {
	applyMetadata,
	buildApplyBody,
	fetchCoverPreview,
	InvalidMetadataResponseError,
	lookupCandidates,
	normalizeLookup,
	problemCode,
	saveMetadata,
	uploadBookCover
} from './api.js';
import {
	candidateClears,
	candidateOffers,
	candidateValues,
	currentValues,
	matchesCurrent,
	pruneSelections,
	selectCandidateValues,
	selectField,
	selectionCount
} from './merge.js';
import { ObjectUrlSlot } from './object-url.js';
import type { Candidate, ProviderResult } from './types.js';

afterEach(() => vi.restoreAllMocks());

const book = (overrides: Partial<Book> = {}): Book => ({
	id: 1,
	library_id: 1,
	owner_id: null,
	visibility: 'library',
	can_manage_visibility: false,
	title: 'Current',
	sort_title: 'Current',
	subtitle: 'Old subtitle',
	description: null,
	language: 'en',
	publisher: null,
	published_date: null,
	page_count: 100,
	cover_url: null,
	cover_source: null,
	authors: [
		{ id: 2, name: 'Second', role: 'translator', position: 1 },
		{ id: 1, name: 'First', role: 'author', position: 0 }
	],
	series: { id: 3, name: 'Saga', index: null, total: null },
	tags: [{ id: 1, name: 'Fantasy' }],
	genres: [],
	moods: [],
	age_rating: null,
	content_rating: null,
	ratings: [],
	identifiers: [{ scheme: 'isbn13', value: '9780000000001' }],
	files: [],
	field_sources: [],
	created_at: '2026-11-04T00:00:00Z',
	updated_at: '2026-11-04T00:00:00Z',
	...overrides
});

const candidate = (overrides: Partial<Candidate> = {}): Candidate => ({
	provider: 'openlibrary',
	reference: '/works/OL1W',
	title: 'Candidate',
	subtitle: null,
	authors: [{ name: 'B', role: 'author' }, { name: 'A', role: 'translator' }],
	description: 'A description',
	publisher: 'Pub',
	published_date: '2020-05',
	language: 'en',
	page_count: 321,
	series: { name: 'Saga', index: 2.5, total: null },
	tags: ['Fantasy', 'Epic'],
	genres: [],
	moods: [],
	age_rating: null,
	content_rating: null,
	rating: null,
	rating_count: null,
	identifiers: [{ scheme: 'isbn13', value: '9780000000002' }],
	cover_url: 'https://covers.openlibrary.org/b/id/1-L.jpg',
	...overrides
});

const providers = (): ProviderResult[] => [
	{ provider: 'openlibrary', candidates: [candidate()], error: null },
	{ provider: 'google', candidates: [], error: { code: 'upstream_error', message: 'Provider failed' } },
	{ provider: 'neodb', candidates: [candidate({ provider: 'neodb', reference: 'uuid-1', cover_url: null })], error: null }
];

describe('metadata lookup and apply API', () => {
	it('keeps successful providers when another provider fails and normalizes null arrays', async () => {
		const spy = vi.spyOn(api, 'request').mockResolvedValue({
			request_key: 'key-1',
			query: { title: 'Current' },
			providers: [
				{ provider: 'openlibrary', candidates: [{ ...candidate(), tags: null, identifiers: null }], error: null },
				{ provider: 'google', candidates: null, error: { code: 'unavailable', message: 'x' } }
			]
		});
		const result = await lookupCandidates(1);
		expect(spy).toHaveBeenCalledWith('/books/1/metadata/candidates', expect.objectContaining({ method: 'POST' }));
		expect(spy.mock.calls[0][1]).not.toHaveProperty('body');
		expect(result.request_key).toBe('key-1');
		expect(result.providers[0].candidates[0].tags).toEqual([]);
		expect(result.providers[0].candidates[0]).toMatchObject({ genres: [], moods: [], age_rating: null, rating: null });
		expect(result.providers[1]).toEqual({ provider: 'google', candidates: [], error: { code: 'unavailable', message: 'x' } });
	});

	it('normalizes missing new candidate fields to empty defaults', () => {
		const { genres: _g, moods: _m, age_rating: _a, content_rating: _c, rating: _r, rating_count: _n, ...old } = candidate();
		const result = normalizeLookup({
			request_key: 'k', providers: [{ provider: 'x', candidates: [{ ...old, series: { name: 'S', index: 1 } }] }]
		});
		expect(result.providers[0].candidates[0]).toMatchObject({
			genres: [], moods: [], age_rating: null, content_rating: null, rating: null, rating_count: null,
			series: { name: 'S', index: 1, total: null }
		});
	});

	it('sends a trimmed custom search body only when a query is given', async () => {
		const spy = vi.spyOn(api, 'request').mockResolvedValue({ request_key: 'key-2', query: {}, providers: [] });
		await lookupCandidates(1, { isbn: ' 978 ', title: '  ', author: 'Ann', providers: ['neodb', 'neodb', ' '] });
		expect(spy.mock.calls[0][1]).toEqual(expect.objectContaining({
			method: 'POST', body: { isbn: '978', author: 'Ann', providers: ['neodb'] }
		}));
		await lookupCandidates(1, undefined);
		expect(spy.mock.calls[1][1]).not.toHaveProperty('body');
	});

	it('rejects lookups without an opaque request key', () => {
		expect(() => normalizeLookup({ providers: [] })).toThrow(InvalidMetadataResponseError);
		expect(() => normalizeLookup({ request_key: 'k', providers: [{ provider: 'x', candidates: [{}] }] })).toThrow(
			InvalidMetadataResponseError
		);
	});

	it('sends only provider references with the retained request key, never values', async () => {
		const updated = book({ title: 'Candidate' });
		const spy = vi.spyOn(api, 'request').mockResolvedValue({ book: updated });
		const selections = selectField(selectField({}, 'title', candidate()), 'cover', candidate());
		await expect(applyMetadata(1, 'key-1', selections)).resolves.toBe(updated);
		expect(spy).toHaveBeenCalledWith('/books/1/metadata/apply', {
			method: 'POST',
			body: {
				request_key: 'key-1',
				fields: {
					title: { provider: 'openlibrary', reference: '/works/OL1W' },
					cover: { provider: 'openlibrary', reference: '/works/OL1W' }
				}
			}
		});
		expect(JSON.stringify(spy.mock.calls[0][1])).not.toContain('covers.openlibrary.org');
	});

	it('omits unselected fields instead of clearing them and refuses empty applies', async () => {
		expect(buildApplyBody('k', { subtitle: undefined, title: candidate() })).toEqual({
			request_key: 'k',
			fields: { title: { provider: 'openlibrary', reference: '/works/OL1W' } }
		});
		const spy = vi.spyOn(api, 'request');
		await expect(applyMetadata(1, 'k', {})).rejects.toThrow();
		expect(spy).not.toHaveBeenCalled();
	});

	it('surfaces 409 conflicts so the caller can repeat the lookup', async () => {
		vi.spyOn(api, 'request').mockRejectedValue(new ApiError(409, 'Conflict', '{}', { status: 409 }));
		await expect(applyMetadata(1, 'stale', { title: candidate() })).rejects.toMatchObject({ status: 409 });
	});

	it('saves manual patches without a lookup and combines patches with trusted selections', async () => {
		const updated = book({ subtitle: null });
		const spy = vi.spyOn(api, 'request').mockResolvedValue({ book: updated });
		await expect(saveMetadata(1, { subtitle: null, tags: [] }, null, {})).resolves.toBe(updated);
		expect(spy).toHaveBeenLastCalledWith('/books/1', {
			method: 'PATCH', body: { subtitle: null, tags: [] }
		});
		await expect(saveMetadata(1, { subtitle: null }, 'key-1', { title: candidate() })).resolves.toBe(updated);
		expect(spy).toHaveBeenLastCalledWith('/books/1/metadata/apply', {
			method: 'POST',
			body: {
				request_key: 'key-1',
				fields: { title: { provider: 'openlibrary', reference: '/works/OL1W' } },
				patch: { subtitle: null }
			}
		});
		await saveMetadata(1, {}, 'key-1', { cover: candidate() });
		expect(spy).toHaveBeenLastCalledWith('/books/1/metadata/apply', {
			method: 'POST',
			body: { request_key: 'key-1', fields: { cover: { provider: 'openlibrary', reference: '/works/OL1W' } } }
		});
	});

	it('rejects no-op saves, missing lookup keys, and invalid save responses', async () => {
		const spy = vi.spyOn(api, 'request');
		await expect(saveMetadata(1, {}, null, {})).rejects.toThrow('No metadata changes');
		await expect(saveMetadata(1, { title: undefined }, null, {})).rejects.toThrow('No metadata changes');
		await expect(saveMetadata(1, {}, 'key-1', { title: undefined })).rejects.toThrow('No metadata changes');
		await expect(saveMetadata(1, { title: 'Changed' }, null, { cover: candidate() })).rejects.toThrow('request key');
		await expect(saveMetadata(1, {}, '', { title: candidate() })).rejects.toThrow('request key');
		expect(spy).not.toHaveBeenCalled();
		spy.mockResolvedValue({ book: book({ id: 2 }) });
		await expect(saveMetadata(1, { title: 'Changed' }, null, {})).rejects.toThrow(InvalidMetadataResponseError);
		spy.mockRejectedValue(new ApiError(409, 'Conflict', '{}', { status: 409 }));
		await expect(saveMetadata(1, { tags: [] }, 'stale', { title: candidate() })).rejects.toMatchObject({ status: 409 });
	});

	it('fetches cover previews through the server with the same request key', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
			new Response(new Blob([new Uint8Array([0xff, 0xd8])]), { headers: { 'content-type': 'image/jpeg' } })
		);
		const blob = await fetchCoverPreview(4, 'key-1', candidate(), undefined, fetcher);
		expect(blob.type).toBe('image/jpeg');
		const [url, init] = fetcher.mock.calls[0];
		expect(url).toBe('/api/v1/books/4/metadata/cover');
		expect(JSON.parse(String(init?.body))).toEqual({ request_key: 'key-1', provider: 'openlibrary', reference: '/works/OL1W' });
		expect(init?.redirect).toBe('error');

		fetcher.mockResolvedValue(new Response('<html>', { headers: { 'content-type': 'text/html' } }));
		await expect(fetchCoverPreview(4, 'key-1', candidate(), undefined, fetcher)).rejects.toThrow(InvalidMetadataResponseError);
		fetcher.mockResolvedValue(new Response('{"status":409}', { status: 409, headers: { 'content-type': 'application/problem+json' } }));
		await expect(fetchCoverPreview(4, 'key-1', candidate(), undefined, fetcher)).rejects.toMatchObject({ status: 409 });
	});

	it('uploads a local cover as raw image bytes with source=upload', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(
			new Response('{"cover_sha256":"abc123","cover_source":"upload"}', {
				status: 200, headers: { 'content-type': 'application/json' }
			})
		);
		const file = new Blob([new Uint8Array([137, 80, 78, 71])], { type: 'image/png' });
		await expect(uploadBookCover(7, file, fetcher)).resolves.toEqual({ cover_sha256: 'abc123', cover_source: 'upload' });
		const [url, init] = fetcher.mock.calls[0];
		expect(url).toBe('/api/v1/books/7/cover?source=upload');
		expect(init?.method).toBe('PUT');
		expect(init?.body).toBe(file);
		expect(new Headers(init?.headers).get('content-type')).toBe('image/png');
		expect(init?.credentials).toBe('same-origin');
		expect(init?.redirect).toBe('error');

		const rejected = vi.fn<typeof fetch>();
		await expect(uploadBookCover(7, new Blob(['x']), rejected)).rejects.toThrow('content type');
		expect(rejected).not.toHaveBeenCalled();
	});

	it('reads the fine-grained problem code from failed cover requests', async () => {
		const problem = { status: 502, title: 'Bad Gateway', code: 'cover_http_status' };
		const fetcher = vi.fn<typeof fetch>().mockImplementation(async () => new Response(JSON.stringify(problem), {
			status: 502, headers: { 'content-type': 'application/problem+json' }
		}));
		await expect(fetchCoverPreview(4, 'key-1', candidate(), undefined, fetcher))
			.rejects.toMatchObject({ status: 502, problem: { code: 'cover_http_status' } });
		await expect(uploadBookCover(4, new Blob(['x'], { type: 'image/png' }), fetcher))
			.rejects.toMatchObject({ status: 502, problem: { code: 'cover_http_status' } });

		let caught: unknown;
		try {
			await fetchCoverPreview(4, 'key-1', candidate(), undefined, fetcher);
		} catch (cause) {
			caught = cause;
		}
		expect(problemCode(caught)).toBe('cover_http_status');
		expect(problemCode(new ApiError(502, '', '', { ...problem, code: 'not a code!' }))).toBe('');
		expect(problemCode(new Error('network'))).toBe('');
	});

});

describe('candidate mapping and selection', () => {
	it('preserves author order and roles, nullable series index, and identifiers', () => {
		const label = (role: string) => role.toUpperCase();
		expect(currentValues(book(), 'authors', label)).toEqual(['First (AUTHOR)', 'Second (TRANSLATOR)']);
		expect(candidateValues(candidate(), 'authors', label)).toEqual(['B (AUTHOR)', 'A (TRANSLATOR)']);
		expect(currentValues(book(), 'series')).toEqual(['Saga']);
		expect(candidateValues(candidate(), 'series')).toEqual(['Saga #2.5']);
		expect(candidateValues(candidate(), 'identifiers')).toEqual(['isbn13: 9780000000002']);
		expect(candidateValues(candidate(), 'tags')).toEqual(['Fantasy', 'Epic']);
	});

	it('maps genres, moods, age and content ratings, series totals and provider ratings', () => {
		const rich = candidate({
			genres: ['Fiction'], moods: ['dark'], age_rating: 16, content_rating: 'mature', rating: 4.25, rating_count: 12,
			series: { name: 'Saga', index: 2, total: 5 }
		});
		expect(candidateValues(rich, 'series')).toEqual(['Saga #2 / 5']);
		expect(candidateValues(rich, 'age_rating')).toEqual(['16']);
		expect(candidateValues(rich, 'content_rating')).toEqual(['mature']);
		expect(candidateValues(rich, 'ratings')).toEqual(['openlibrary: ★ 4.25 # 12']);
		expect(currentValues(book({ genres: ['Fiction'] }), 'genres')).toEqual(['Fiction']);
		expect(matchesCurrent(book({ moods: ['Dark'] }), rich, 'moods')).toBe(true);
		expect(matchesCurrent(book({ ratings: [{ provider: 'openlibrary', rating: 4.25, count: 12 }] }), rich, 'ratings')).toBe(true);
		expect(matchesCurrent(book({ ratings: [{ provider: 'neodb', rating: 4.25, count: 12 }] }), rich, 'ratings')).toBe(false);
		expect(candidateOffers(rich, 'ratings')).toBe(true);
		expect(candidateOffers(candidate(), 'ratings')).toBe(false);
		expect(candidateClears(candidate(), 'genres')).toBe(true);
		expect(Object.keys(selectCandidateValues({}, rich))).toEqual(
			expect.arrayContaining(['genres', 'moods', 'age_rating', 'content_rating', 'ratings'])
		);
	});

	it('only offers covers with a cached URL and marks empty values as explicit clears', () => {
		expect(candidateOffers(candidate({ cover_url: null }), 'cover')).toBe(false);
		expect(candidateOffers(candidate(), 'cover')).toBe(true);
		expect(candidateOffers(candidate({ title: '  ' }), 'title')).toBe(false);
		expect(candidateClears(candidate(), 'subtitle')).toBe(true);
		expect(candidateClears(candidate({ tags: [] }), 'tags')).toBe(true);
		expect(candidateClears(candidate(), 'description')).toBe(false);
		expect(matchesCurrent(book(), candidate({ tags: ['fantasy'] }), 'tags')).toBe(true);
		expect(matchesCurrent(book(), candidate(), 'language')).toBe(true);
	});

	it('selects fields independently and keeps the current value by default', () => {
		let selections = selectField({}, 'title', candidate());
		selections = selectField(selections, 'description', candidate({ provider: 'neodb', reference: 'uuid-1' }));
		expect(selections.title).toEqual({ provider: 'openlibrary', reference: '/works/OL1W' });
		expect(selections.description).toEqual({ provider: 'neodb', reference: 'uuid-1' });
		expect(selectionCount(selections)).toBe(2);
		selections = selectField(selections, 'title', null);
		expect('title' in selections).toBe(false);
	});

	it('chooses all non-empty values from a candidate without selecting clears', () => {
		const selections = selectCandidateValues({}, candidate());
		expect(Object.keys(selections).sort()).toEqual(
			['authors', 'cover', 'description', 'identifiers', 'language', 'page_count', 'published_date', 'publisher', 'series', 'tags', 'title'].sort()
		);
		expect(selections.subtitle).toBeUndefined();
	});

	it('the use-all hint is descriptive copy: selections still exclude empty fields', () => {
		const english = en as unknown as Record<string, unknown>;
		const chinese = zh as unknown as Record<string, unknown>;
		expect(typeof english['metadata.use_all_hint']).toBe('string');
		expect(typeof chinese['metadata.use_all_hint']).toBe('string');
		const selections = selectCandidateValues({}, candidate({ subtitle: '' }));
		expect(selections.subtitle).toBeUndefined();
		expect(Object.keys(selections)).toContain('title');
		expect(Object.keys(selections)).toContain('cover');
	});

	it('drops selections that are absent from a repeated lookup', () => {
		const selections = selectField(selectField({}, 'title', candidate()), 'cover', { provider: 'neodb', reference: 'uuid-1' });
		const pruned = pruneSelections(selections, providers());
		expect(pruned).toEqual({ title: { provider: 'openlibrary', reference: '/works/OL1W' } });
		expect(pruneSelections(selections, [])).toEqual({});
	});
});

describe('cover object URL lifecycle', () => {
	it('revokes the previous URL when replaced and on clear', () => {
		let next = 0;
		const urls = { createObjectURL: vi.fn(() => `blob:${++next}`), revokeObjectURL: vi.fn() };
		const slot = new ObjectUrlSlot(urls);
		expect(slot.set(new Blob(['a']))).toBe('blob:1');
		expect(slot.set(new Blob(['b']))).toBe('blob:2');
		expect(urls.revokeObjectURL).toHaveBeenCalledWith('blob:1');
		slot.clear();
		slot.clear();
		expect(urls.revokeObjectURL).toHaveBeenCalledTimes(2);
		expect(urls.revokeObjectURL).toHaveBeenLastCalledWith('blob:2');
		expect(slot.url).toBeNull();
	});
});

describe('metadata translations', () => {
	it('defines the same W6 keys in English and Chinese', () => {
		const english = Object.keys(en).filter((key) => key.startsWith('metadata.'));
		const chinese = Object.keys(zh).filter((key) => key.startsWith('metadata.'));
		expect(english.length).toBeGreaterThan(40);
		expect(chinese.sort()).toEqual(english.sort());
	});
});
