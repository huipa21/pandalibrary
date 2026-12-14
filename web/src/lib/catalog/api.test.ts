import en from '../../../messages/en.json';
import zh from '../../../messages/zh.json';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import type { Shelf } from '#lib/shelves/types.js';
import { buildBooksPath, buildPagePath, DEFAULT_PAGE_SIZE, archiveBook, archiveBooks, deleteBook, deleteBooks, getBook, getBookShelves, hideBook, listAllLibraries, lockPersonalShelf, MAX_PAGE_SIZE, copyBook, copyBooks, personalShelfInfo, personalShelfStorage, unhideBook, unarchiveBook, unlockPersonalShelf } from './api';
import { allowsCatalogFilters, bookFiltersFromSearch, hasNextPage, normalizeReadingStatus, readingStatuses, selectedSort, setCatalogFilter } from './query';

afterEach(() => vi.restoreAllMocks());

describe('getBookShelves', () => {
	const shelf: Shelf = {
		id: 7,
		kind: 'private',
		system_key: 'favorites',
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
	const copiedBook = (id: number, libraryId: number) => ({
		id, library_id: libraryId, title: `Book ${id}`, sort_title: `Book ${id}`, visibility: 'private'
	});
	const pendingSubmission = (bookId: number) => ({
		id: 200 + bookId, book_id: bookId, status: 'pending_review', title: `Book ${bookId}`
	});

	it('deletes one book and validates the server confirmation', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ deleted: true });
		await expect(deleteBook(21)).resolves.toBeUndefined();
		expect(request).toHaveBeenCalledWith('/books/21', { method: 'DELETE' });

		request.mockResolvedValueOnce({ deleted: false });
		await expect(deleteBook(22)).rejects.toThrow('did not confirm');
	});

	it('posts an empty copy body and unwraps a valid copied response', async () => {
		const book = copiedBook(5, 7);
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce({ status: 'copied', book });
		await expect(copyBook(2)).resolves.toEqual({ status: 'copied', book });
		expect(request).toHaveBeenCalledWith('/books/2/copy', { method: 'POST', body: {} });

		request.mockResolvedValueOnce({ status: 'copied', book: { ...book, id: 2 } });
		await expect(copyBook(2)).rejects.toThrow('invalid copied book');

		request.mockResolvedValueOnce({ status: 'copied', book: { ...book, visibility: 'public' } });
		await expect(copyBook(2)).rejects.toThrow('invalid copied book');
	});

	it('accepts an idempotent exists response only with a positive book ID', async () => {
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'exists', book_id: 5 })
			.mockResolvedValueOnce({ status: 'exists', book_id: 0 });
		await expect(copyBook(2)).resolves.toEqual({ status: 'exists', book_id: 5 });
		await expect(copyBook(2)).rejects.toThrow('invalid existing book');
	});

	it('accepts a pending review response only with a positive submission ID', async () => {
		const submission = pendingSubmission(4);
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'pending_review', book: copiedBook(4, 1), submission })
			.mockResolvedValueOnce({ status: 'pending_review', submission: { ...submission, id: 0 } })
			.mockResolvedValueOnce({ status: 'unknown' });
		await expect(copyBook(4)).resolves.toEqual({ status: 'pending_review', book: copiedBook(4, 1), submission });
		await expect(copyBook(4)).rejects.toThrow('invalid copy submission');
		await expect(copyBook(4)).rejects.toThrow('invalid copy response');
	});

	it('deduplicates selected IDs and reports partial copy failures', async () => {
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'copied', book: copiedBook(5, 7) })
			.mockRejectedValueOnce(new Error('copy failed'));
		await expect(copyBooks([2, 2, 3, 0, Number.NaN])).resolves.toEqual({ succeeded: [2], failed: [3] });
		expect(request.mock.calls.map(([path, options]) => [path, options?.method, options?.body])).toEqual([
			['/books/2/copy', 'POST', {}],
			['/books/3/copy', 'POST', {}]
		]);
	});

	it('counts pending review and existing responses as successful bulk copies', async () => {
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'pending_review', submission: pendingSubmission(6) })
			.mockResolvedValueOnce({ status: 'copied', book: copiedBook(17, 4) })
			.mockResolvedValueOnce({ status: 'exists', book_id: 8 });
		await expect(copyBooks([6, 7, 8])).resolves.toEqual({ succeeded: [6, 7, 8], failed: [] });
	});

	it('accepts an immediate administrator publication', async () => {
		const submission = { id: 9, book_id: 8, status: 'importing', title: 'Book 8' };
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'published', book: copiedBook(8, 1), submission })
			.mockResolvedValueOnce({ status: 'published' });
		await expect(copyBook(8)).resolves.toEqual({ status: 'published', book: copiedBook(8, 1), submission });
		await expect(copyBook(8)).rejects.toThrow('invalid copy submission');
		expect(request).toHaveBeenCalledTimes(2);
	});

	it('counts immediate publications as successful bulk copies', async () => {
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'published', submission: { id: 9, book_id: 8, status: 'importing', title: 'Book 8' } })
			.mockResolvedValueOnce({ status: 'copied', book: copiedBook(17, 4) });
		await expect(copyBooks([8, 7])).resolves.toEqual({ succeeded: [8, 7], failed: [] });
	});

	it('counts a book the public library already holds as a successful bulk copy', async () => {
		vi.spyOn(api, 'request')
			.mockRejectedValueOnce(
				new ApiError(409, 'Conflict', '', {
					type: 'about:blank',
					title: 'Conflict',
					status: 409,
					detail: 'the book is already in the public library',
					code: 'already_in_public_library'
				})
			)
			.mockRejectedValueOnce(new Error('copy failed'));
		await expect(copyBooks([9, 10])).resolves.toEqual({ succeeded: [9], failed: [10] });
	});

	it('summarizes successful and failed deletions', async () => {
		vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ deleted: true })
			.mockRejectedValueOnce(new Error('book is unavailable'));
		await expect(deleteBooks([4, 5])).resolves.toEqual({ succeeded: [4], failed: [5] });
	});

	it('archives one book and summarizes partial bulk archive failures', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce({});
		await expect(archiveBook(21)).resolves.toBeUndefined();
		expect(request).toHaveBeenCalledWith('/admin/books/21/archive', { method: 'POST' });

		request.mockReset().mockResolvedValueOnce({});
		await expect(unarchiveBook(21)).resolves.toBeUndefined();
		expect(request).toHaveBeenCalledWith('/admin/books/21/unarchive', { method: 'POST' });

		request.mockReset()
			.mockResolvedValueOnce({})
			.mockRejectedValueOnce(new Error('forbidden'));
		await expect(archiveBooks([4, 4, 5])).resolves.toEqual({ succeeded: [4], failed: [5] });
		expect(request.mock.calls).toEqual([
			['/admin/books/4/archive', { method: 'POST' }],
			['/admin/books/5/archive', { method: 'POST' }]
		]);
	});

	it('passes an AbortSignal through single and bulk book requests', async () => {
		const controller = new AbortController();
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ status: 'copied', book: copiedBook(131, 4) })
			.mockResolvedValueOnce({ deleted: true })
			.mockResolvedValueOnce({ status: 'pending_review', submission: pendingSubmission(33) })
			.mockResolvedValueOnce({ deleted: true });

		await copyBook(31, controller.signal);
		await deleteBook(32, controller.signal);
		await copyBooks([33], controller.signal);
		await deleteBooks([34], controller.signal);

		expect(request.mock.calls).toEqual([
			['/books/31/copy', { method: 'POST', body: {}, signal: controller.signal }],
			['/books/32', { method: 'DELETE', signal: controller.signal }],
			['/books/33/copy', { method: 'POST', body: {}, signal: controller.signal }],
			['/books/34', { method: 'DELETE', signal: controller.signal }]
		]);
	});

	it('keeps unprocessed IDs in failed when a bulk request is aborted', async () => {
		const copyController = new AbortController();
		const request = vi.spyOn(api, 'request').mockImplementationOnce(async () => {
			copyController.abort();
			return { status: 'copied', book: copiedBook(141, 8) };
		});
		await expect(copyBooks([41, 42, 43], copyController.signal)).resolves.toEqual({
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
			{ library_id: 4, author_id: 8, series_id: 11, tag_id: 13, reading_status: 'unread,reading' },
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
			reading_status: 'unread,reading',
			sort: 'series',
			cursor: 'opaque cursor'
		});
	});

	it('normalizes reading status filters in canonical order and drops unknown values', () => {
		expect(readingStatuses(null)).toEqual([]);
		expect(readingStatuses('reading,unread,reading,bogus')).toEqual(['unread', 'reading']);
		expect(normalizeReadingStatus('finished,reading,unread')).toBe('unread,reading,finished');
		expect(normalizeReadingStatus('bogus')).toBe('');
		expect(bookFiltersFromSearch({ library_id: 5 }, new URLSearchParams('reading_status=reading,unread')))
			.toEqual({ library_id: 5, reading_status: 'unread,reading' });
		expect(bookFiltersFromSearch({ series_id: 3 }, new URLSearchParams('reading_status=unread')))
			.toEqual({ series_id: 3 });
	});

	it('clears the reading status key and its cursor when the filter changes', () => {
		const current = new URLSearchParams('reading_status=unread,reading&cursor=opaque');
		const updated = setCatalogFilter(current, 'reading_status', '');

		expect(updated.has('reading_status')).toBe(false);
		expect(updated.has('cursor')).toBe(false);
		expect(setCatalogFilter(current, 'reading_status', 'finished').toString())
			.toBe('reading_status=finished');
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

	it('resolves every catalog sort, including descending title and recently read', () => {
		expect(selectedSort(new URLSearchParams('sort=title'))).toBe('title');
		expect(selectedSort(new URLSearchParams('sort=title_desc'))).toBe('title_desc');
		expect(selectedSort(new URLSearchParams('sort=added'))).toBe('added');
		expect(selectedSort(new URLSearchParams('sort=read'))).toBe('read');
		expect(selectedSort(new URLSearchParams('sort=series'), 3)).toBe('series');
		expect(selectedSort(new URLSearchParams('sort=other'))).toBe('title');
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

describe('personal shelf catalog API', () => {
	it('requests hidden books only when the filter asks for them', () => {
		const plain = new URLSearchParams(buildBooksPath({ library_id: 9 }, 'title').split('?')[1]);
		const hidden = new URLSearchParams(buildBooksPath({ library_id: 9, include_hidden: true }, 'title').split('?')[1]);
		expect(plain.has('include_hidden')).toBe(false);
		expect(hidden.get('include_hidden')).toBe('1');
	});

	it('reads book details with include_hidden and unwraps the envelope', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ book: { id: 21 } });
		await expect(getBook(21, { includeHidden: true })).resolves.toEqual({ id: 21 });
		expect(request).toHaveBeenCalledWith('/books/21?include_hidden=1', {});
		await getBook(22);
		expect(request).toHaveBeenLastCalledWith('/books/22', {});
	});

	it('reads, unlocks and locks the private shelf', async () => {
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce({ library: { id: 3, personal: true }, unlocked: false })
			.mockResolvedValueOnce({ unlocked: true })
			.mockResolvedValueOnce({});
		await expect(personalShelfInfo()).resolves.toEqual({ library: { id: 3, personal: true }, unlocked: false });
		await unlockPersonalShelf('secret');
		await lockPersonalShelf();
		expect(request.mock.calls).toEqual([
			['/me/private-shelf', {}],
			['/me/private-shelf/unlock', { method: 'POST', body: { password: 'secret' } }],
			['/me/private-shelf/lock', { method: 'POST' }]
		]);
	});

	it('rejects an incomplete private shelf response', async () => {
		vi.spyOn(api, 'request').mockResolvedValue({ library: null });
		await expect(personalShelfInfo()).rejects.toThrow('invalid private-shelf data');
	});

	it('hides and unhides personal-shelf books', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ hidden: true });
		await hideBook(5);
		await unhideBook(5);
		expect(request.mock.calls).toEqual([
			['/books/5/hidden', { method: 'PUT' }],
			['/books/5/hidden', { method: 'DELETE' }]
		]);
	});

	it('reads private-shelf storage usage and limits', async () => {
		const storage = {
			usage: {
				books: 2, files: 3, bytes: 100, trashed_books: 0, trashed_files: 0, trashed_bytes: 0,
				staging_files: 1, staging_bytes: 10, total_files: 4, total_bytes: 110
			},
			limits: { version: 1, max_books: 5, max_files: 0, max_bytes: 1000 }
		};
		const request = vi.spyOn(api, 'request').mockResolvedValue(storage);
		const controller = new AbortController();
		await expect(personalShelfStorage()).resolves.toEqual(storage);
		await personalShelfStorage(controller.signal);
		expect(request.mock.calls).toEqual([
			['/me/private-shelf/storage', {}],
			['/me/private-shelf/storage', { signal: controller.signal }]
		]);
	});
});
