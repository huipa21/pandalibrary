import en from '../../../messages/en.json';
import zh from '../../../messages/zh.json';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import type { Shelf } from '#lib/shelves/types.js';
import { buildBooksPath, buildPagePath, DEFAULT_PAGE_SIZE, deleteBook, deleteBooks, getBookShelves, listAllLibraries, MAX_PAGE_SIZE, moveBook, moveBooks } from './api';
import { allowsCatalogFilters, bookFiltersFromSearch, hasNextPage, selectedSort, setCatalogFilter } from './query';

afterEach(() => vi.restoreAllMocks());

describe('getBookShelves', () => {
	const shelf: Shelf = {
		id: 7,
		kind: 'private',
		mode: 'manual',
		system_key: 'favorites',
		rules: null,
		owner_id: 1,
		name: 'Favorites',
		description: null,
		created_by: 1,
		visible_book_count: 2,
		created_at: '2026-11-03T00:00:00Z',
		updated_at: '2026-11-03T00:00:00Z'
	};

	it('requests the book shelves endpoint and unwraps the shelves envelope', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ shelves: [shelf] });
		const controller = new AbortController();

		await expect(getBookShelves(21)).resolves.toEqual([shelf]);
		await expect(getBookShelves(22, controller.signal)).resolves.toEqual([shelf]);

		expect(request.mock.calls).toEqual([
			['/books/21/shelves', {}],
			['/books/22/shelves', { signal: controller.signal }]
		]);
	});

	it('propagates request failures', async () => {
		vi.spyOn(api, 'request').mockRejectedValue(new Error('not found'));
		await expect(getBookShelves(404)).rejects.toThrow('not found');
	});
});

describe('bulk book actions', () => {
	it('deletes one book and validates the server confirmation', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ deleted: true });
		await expect(deleteBook(21)).resolves.toBeUndefined();
		expect(request).toHaveBeenCalledWith('/books/21', { method: 'DELETE' });

		request.mockResolvedValueOnce({ deleted: false });
		await expect(deleteBook(22)).rejects.toThrow('did not confirm');
	});

	it('deduplicates selected IDs and reports partial move failures', async () => {
		const book = (id: number, libraryId: number) => ({
			id, library_id: libraryId, title: `Book ${id}`, sort_title: `Book ${id}`
		});
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ book: book(2, 7) })
			.mockRejectedValueOnce(new Error('destination conflict'));
		await expect(moveBooks([2, 2, 3, 0, Number.NaN], 7)).resolves.toEqual({ succeeded: [2], failed: [3] });
		expect(request.mock.calls.map(([path, options]) => [path, options?.method, options?.body])).toEqual([
			['/books/2', 'PATCH', { library_id: 7 }],
			['/books/3', 'PATCH', { library_id: 7 }]
		]);
	});

	it('summarizes successful and failed deletions', async () => {
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ deleted: true })
			.mockRejectedValueOnce(new Error('book is unavailable'));
		await expect(deleteBooks([4, 5])).resolves.toEqual({ succeeded: [4], failed: [5] });
	});

	it('passes an AbortSignal through single and bulk book requests', async () => {
		const book = (id: number, libraryId: number) => ({
			id, library_id: libraryId, title: `Book ${id}`, sort_title: `Book ${id}`
		});
		const controller = new AbortController();
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ book: book(31, 4) })
			.mockResolvedValueOnce({ deleted: true })
			.mockResolvedValueOnce({ book: book(33, 4) })
			.mockResolvedValueOnce({ deleted: true });

		await moveBook(31, 4, controller.signal);
		await deleteBook(32, controller.signal);
		await moveBooks([33], 4, controller.signal);
		await deleteBooks([34], controller.signal);

		expect(request.mock.calls).toEqual([
			['/books/31', { method: 'PATCH', body: { library_id: 4 }, signal: controller.signal }],
			['/books/32', { method: 'DELETE', signal: controller.signal }],
			['/books/33', { method: 'PATCH', body: { library_id: 4 }, signal: controller.signal }],
			['/books/34', { method: 'DELETE', signal: controller.signal }]
		]);
	});

	it('keeps unprocessed IDs in failed when a bulk request is aborted', async () => {
		const book = (id: number, libraryId: number) => ({
			id, library_id: libraryId, title: `Book ${id}`, sort_title: `Book ${id}`
		});
		const moveController = new AbortController();
		const request = vi.spyOn(api, 'request').mockImplementationOnce(async () => {
			moveController.abort();
			return { book: book(41, 8) };
		});
		await expect(moveBooks([41, 42, 43], 8, moveController.signal)).resolves.toEqual({
			succeeded: [41], failed: [42, 43]
		});
		expect(request).toHaveBeenCalledTimes(1);

		const deleteController = new AbortController();
		request.mockReset().mockImplementationOnce(async () => {
			deleteController.abort();
			return { deleted: true };
		});
		await expect(deleteBooks([51, 52], deleteController.signal)).resolves.toEqual({
			succeeded: [51], failed: [52]
		});
		expect(request).toHaveBeenCalledTimes(1);
	});
});

describe('catalog API helpers', () => {
	it('loads every sidebar library page without repeating a cursor', async () => {
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ items: [{ id: 1 }], next_cursor: 'next' })
			.mockResolvedValueOnce({ items: [{ id: 2 }], next_cursor: null });
		await expect(listAllLibraries()).resolves.toEqual([{ id: 1 }, { id: 2 }]);
		expect(request.mock.calls[1][0]).toContain('cursor=next');

		request.mockReset().mockResolvedValue({ items: [], next_cursor: 'loop' });
		await expect(listAllLibraries()).rejects.toThrow('repeated pagination cursor');
	});

	it('uses the bounded default page size and preserves opaque cursors', () => {
		const cursor = 'eyJzY29wZSI6ImE/bis+==';
		const path = buildPagePath('/libraries', { cursor });
		const params = new URLSearchParams(path.split('?')[1]);

		expect(params.get('limit')).toBe(String(DEFAULT_PAGE_SIZE));
		expect(params.get('cursor')).toBe(cursor);
		expect(buildPagePath('/tags', { limit: 500 })).toContain(`limit=${MAX_PAGE_SIZE}`);
	});

	it('creates book requests with the C1 filter names and server sort', () => {
		const path = buildBooksPath(
			{ library_id: 4, author_id: 8, series_id: 11, tag_id: 13 },
			'series',
			{ cursor: 'opaque cursor' }
		);
		const params = new URLSearchParams(path.split('?')[1]);

		expect(path.startsWith('/books?')).toBe(true);
		expect(Object.fromEntries(params)).toMatchObject({
			library_id: '4',
			author_id: '8',
			series_id: '11',
			tag_id: '13',
			sort: 'series',
			cursor: 'opaque cursor'
		});
	});

	it('resets cursor when filters or sort change and avoids invalid series sorting', () => {
		const current = new URLSearchParams('author_id=3&series_id=7&sort=series&cursor=opaque');
		const updated = setCatalogFilter(current, 'series_id', '');

		expect(updated.has('cursor')).toBe(false);
		expect(updated.has('series_id')).toBe(false);
		expect(updated.has('sort')).toBe(false);
		expect(selectedSort(updated)).toBe('title');
		expect(selectedSort(new URLSearchParams('sort=series'))).toBe('title');
	});

	it('keeps entity filters in URL state while applying the current library scope', () => {
		const filters = bookFiltersFromSearch(
			{ library_id: 5 },
			new URLSearchParams('author_id=8&tag_id=12&series_id=bad')
		);

		expect(filters).toEqual({ library_id: 5, author_id: 8, tag_id: 12 });
	});

	it('applies URL filters to the unrestricted All Books scope but not to entity scopes', () => {
		const params = new URLSearchParams('author_id=8&tag_id=12');

		expect(allowsCatalogFilters({})).toBe(true);
		expect(bookFiltersFromSearch({}, params)).toEqual({ author_id: 8, tag_id: 12 });
		expect(allowsCatalogFilters({ series_id: 3 })).toBe(false);
		expect(bookFiltersFromSearch({ series_id: 3 }, params)).toEqual({ series_id: 3 });
	});

	it('treats a null next cursor as the end of the list', () => {
		expect(hasNextPage('opaque')).toBe(true);
		expect(hasNextPage(null)).toBe(false);
	});

	it('defines the same catalog translations in English and Chinese', () => {
		const englishKeys = Object.keys(en).filter((key) => key.startsWith('catalog.'));
		const chineseKeys = Object.keys(zh).filter((key) => key.startsWith('catalog.'));

		expect(englishKeys.length).toBeGreaterThan(0);
		expect(chineseKeys.sort()).toEqual(englishKeys.sort());
	});
});
