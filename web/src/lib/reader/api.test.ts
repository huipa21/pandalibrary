import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '#lib/api/client.js';
import type { BookFile } from '#lib/catalog/types.js';
import { deviceId, downloadBookFile, getBookState, pushMutation, SyncError, type Mutation } from './api.js';

const hash = 'a'.repeat(64);
const file: BookFile = {
	id: 3,
	format: 'epub',
	size_bytes: 10,
	download_url: `/api/v1/books/2/files/3?v=${hash}`,
	original_filename: 'book.epub',
	created_at: '2026-11-01T00:00:00Z'
};
const mutation: Mutation = {
	entity: 'highlights',
	id: 'id',
	op: 'upsert',
	data: { book_id: 2, body_md: 'comment' },
	updated_at: 100
};

afterEach(() => {
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

describe('reader API', () => {
	it('normalizes missing annotation collections from an older server', async () => {
		vi.spyOn(api, 'request').mockResolvedValue({ user_book: null, progress: null, highlights: [] });
		await expect(getBookState(2)).resolves.toMatchObject({ bookmarks: [], page_annotations: [] });
	});

	it('defaults a highlight comment body that an older response omits', async () => {
		vi.spyOn(api, 'request').mockResolvedValue({
			user_book: null,
			progress: null,
			highlights: [{
				id: 'legacy', book_id: 2, book_file_id: 3, locator: { type: 'pdf', page: 1 },
				position: 0.2, text: 'Marked', color: 'yellow', chapter: null,
				created_at: '2026-11-01T00:00:00Z', updated_at: '2026-11-01T00:00:00Z', deleted_at: null, rev: 1
			}]
		});
		const state = await getBookState(2);
		expect(state.highlights).toMatchObject([{ id: 'legacy', body_md: '', text: 'Marked' }]);
	});

	it('downloads only the catalog-provided same-origin hash-versioned URL', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response('book'));
		const blob = await downloadBookFile(2, file, 'https://library.test', fetcher);
		expect(await blob.text()).toBe('book');
		expect(fetcher).toHaveBeenCalledWith(
			`https://library.test${file.download_url}`,
			{ credentials: 'same-origin', redirect: 'error', cache: 'no-store' }
		);
		for (const download_url of [
			'https://evil.test/book',
			'/api/v1/books/2/files/3',
			`/api/v1/books/2/files/4?v=${hash}`,
			`//evil.test/api/v1/books/2/files/3?v=${hash}`
		]) {
			await expect(downloadBookFile(2, { ...file, download_url }, 'https://library.test', fetcher))
				.rejects.toMatchObject({ name: 'InvalidFileUrlError' });
		}
		expect(fetcher).toHaveBeenCalledOnce();
	});

	it('creates and reuses a device id without crypto.randomUUID on insecure origins', () => {
		const store = new Map<string, string>();
		vi.stubGlobal('localStorage', {
			getItem: vi.fn((key: string) => store.get(key) ?? null),
			setItem: vi.fn((key: string, value: string) => { store.set(key, value); })
		});
		const getRandomValues = vi.fn((bytes: Uint8Array) => {
			bytes.fill(0x2a);
			return bytes;
		});
		vi.stubGlobal('crypto', { getRandomValues });

		const id = deviceId();
		expect(id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
		expect(store.get('pandalibrary.reader.device-id')).toBe(id);
		expect(getRandomValues).toHaveBeenCalledOnce();
		expect(deviceId()).toBe(id);
		expect(getRandomValues).toHaveBeenCalledOnce();
	});

	it('surfaces file HTTP failures', async () => {
		const fetcher = vi.fn<typeof fetch>().mockResolvedValue(new Response('missing', { status: 404 }));
		await expect(downloadBookFile(2, file, 'https://library.test', fetcher))
			.rejects.toMatchObject({ name: 'ApiError', status: 404 });
	});

	it('does not report rejected, stale, or malformed mutation responses as success', async () => {
		const request = vi.spyOn(api, 'request');
		request.mockResolvedValueOnce({ results: [{ index: 0, status: 'applied' }] });
		await expect(pushMutation(mutation)).resolves.toBeUndefined();
		expect(request).toHaveBeenCalledWith('/sync/push', expect.objectContaining({
			method: 'POST', body: { mutations: [mutation] }
		}));
		request.mockResolvedValueOnce({ results: [{ index: 0, status: 'rejected', reason: 'book is unavailable' }] });
		await expect(pushMutation(mutation)).rejects.toMatchObject({ status: 'rejected', reason: 'book is unavailable' });
		request.mockResolvedValueOnce({ results: [{ index: 0, status: 'stale' }] });
		await expect(pushMutation(mutation)).rejects.toBeInstanceOf(SyncError);
		request.mockResolvedValueOnce({ results: [] });
		await expect(pushMutation(mutation)).rejects.toMatchObject({ status: 'invalid' });
	});

	it('treats a stale retry of the same append-only session as idempotent', async () => {
		vi.spyOn(api, 'request').mockResolvedValue({ results: [{ index: 0, status: 'stale' }] });
		await expect(pushMutation({ ...mutation, entity: 'reading_sessions' })).resolves.toBeUndefined();
	});
});
