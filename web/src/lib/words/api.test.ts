import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from '#lib/api/client.js';
import {
	deleteBookWord,
	listBookWords,
	lookupBookWord,
	lookupHref,
	wordsErrorKey,
	type BookLookupInput
} from './api.js';

const source = {
	book_file_id: 9,
	locator: { type: 'pdf', page: 2 },
	fraction: 0.25,
	chapter: 'One'
};

afterEach(() => vi.restoreAllMocks());

describe('lookup history API', () => {
	it('links back to the last reader position', () => {
		expect(lookupHref({ book_id: 7, source })).toBe(
			'/read/7/9?locator=%7B%22type%22%3A%22pdf%22%2C%22page%22%3A2%7D&fraction=0.25'
		);
		expect(lookupHref({ book_id: 7, source: { ...source, book_file_id: null } })).toBeNull();
		expect(lookupHref({ book_id: 7, source: { ...source, book_file_id: 0 } })).toBeNull();
		expect(lookupHref({ book_id: 0, source })).toBeNull();
	});

	it('maps request failures to translated messages', () => {
		expect(wordsErrorKey(new ApiError(401, 'Unauthorized', '{}'))).toBe('bv4.words.session');
		expect(wordsErrorKey(new TypeError('offline'))).toBe('bv4.words.connection');
		expect(wordsErrorKey(new ApiError(503, 'Unavailable', '{}'))).toBe('bv4.words.error');
	});

	it('pages by cursor and deletes a lookup without touching wordbooks', async () => {
		const page = { items: [], next_cursor: null, total: 0, max_words: 1000 };
		const request = vi.spyOn(api, 'request')
			.mockResolvedValueOnce(page)
			.mockResolvedValueOnce(page)
			.mockResolvedValueOnce(undefined);
		await listBookWords(7, null);
		expect(request).toHaveBeenLastCalledWith('/books/7/words?limit=50', { signal: undefined });
		await listBookWords(7, 'next', 'apple');
		expect(request).toHaveBeenLastCalledWith('/books/7/words?limit=50&cursor=next&q=apple', { signal: undefined });
		await deleteBookWord(7, 3);
		expect(request).toHaveBeenLastCalledWith('/books/7/words/3', { method: 'DELETE' });
	});

	it('records a reader lookup and returns the live result', async () => {
		const input: BookLookupInput = {
			text: 'apple', kind: 'word', from: 'en', to: 'zh', source
		};
		const response = {
			result: { query: 'apple', term: 'apple', from: 'en', to: 'zh', entries: [] },
			word: null, recorded: true, limit_reached: false
		};
		const request = vi.spyOn(api, 'request').mockResolvedValueOnce(response);
		const signal = new AbortController().signal;
		await expect(lookupBookWord(7, input, { signal })).resolves.toBe(response);
		expect(request).toHaveBeenCalledWith('/books/7/word-lookups', {
			method: 'POST', body: input, signal
		});
	});
});
