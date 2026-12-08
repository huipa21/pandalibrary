import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import { hideBook, hideBooks, listHiddenBooks, unhideBook } from './hidden-books-api.js';
import type { HiddenBook } from './hidden-books-api.js';

afterEach(() => vi.restoreAllMocks());

const hiddenBook = (id: number): HiddenBook =>
	({ id, title: `Book ${id}`, cover_url: null, authors: [], hidden_at: '2026-11-03T00:00:00Z' }) as unknown as HiddenBook;

describe('listHiddenBooks', () => {
	it('pages the viewer-scoped hidden-books endpoint', async () => {
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValue({ items: [hiddenBook(7)], next_cursor: 'next' });
		await expect(listHiddenBooks()).resolves.toEqual({ items: [hiddenBook(7)], next_cursor: 'next' });
		expect(request.mock.calls[0][0]).toBe('/hidden-books?limit=50');

		await listHiddenBooks({ cursor: 'next/+=', limit: 25 });
		const path = request.mock.calls[1][0];
		expect(path.startsWith('/hidden-books?limit=25&cursor=')).toBe(true);
		expect(new URLSearchParams(path.split('?')[1]).get('cursor')).toBe('next/+=');
	});
});

describe('single-book hide state', () => {
	it('hides with PUT and unhides with DELETE on the same path', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ hidden: true });
		await hideBook(7);
		expect(request).toHaveBeenLastCalledWith('/books/7/hidden', { method: 'PUT' });
		await unhideBook(7);
		expect(request).toHaveBeenLastCalledWith('/books/7/hidden', { method: 'DELETE' });
	});

	it('propagates a refused hide so the caller can report it', async () => {
		vi.spyOn(api, 'request').mockRejectedValue(new ApiError(404, 'Not Found', ''));
		await expect(hideBook(7)).rejects.toBeInstanceOf(ApiError);
	});
});

describe('hideBooks', () => {
	it('keeps going after a rejection and reports both sides of the batch', async () => {
		const request = vi
			.spyOn(api, 'request')
			.mockResolvedValueOnce({ hidden: true })
			.mockRejectedValueOnce(new ApiError(404, 'Not Found', ''));
		await expect(hideBooks([3, 5])).resolves.toEqual({ succeeded: [3], failed: [5] });
		expect(request.mock.calls.map((call) => call[0])).toEqual(['/books/3/hidden', '/books/5/hidden']);
	});

	it('hides each book once and skips ids that cannot be book ids', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ hidden: true });
		await expect(hideBooks([4, 4, 0, -1, 2.5])).resolves.toEqual({ succeeded: [4], failed: [] });
		expect(request.mock.calls.map((call) => call[0])).toEqual(['/books/4/hidden']);
	});

	it('marks the remaining books as failed once the request is aborted', async () => {
		const request = vi.spyOn(api, 'request').mockResolvedValue({ hidden: true });
		const controller = new AbortController();
		request.mockImplementationOnce(async () => {
			controller.abort();
			return { hidden: true };
		});
		await expect(hideBooks([6, 8], controller.signal)).resolves.toEqual({ succeeded: [6], failed: [8] });
		expect(request).toHaveBeenCalledTimes(1);
	});
});
