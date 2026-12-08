import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api/client.js';
import * as m from '#lib/paraglide/messages.js';
import type { Book } from '#lib/catalog/types.js';

const mocks = vi.hoisted(() => ({
	getBook: vi.fn(),
	offlineAvailable: vi.fn(() => false),
	downloadedBooks: vi.fn(async () => [] as { book: { id: number }; fileIds: number[] }[]),
	cachedBookForDisplay: vi.fn(async (): Promise<{ book: Book; cover: Blob | null } | null> => null),
	loadOfflineBook: vi.fn(),
	loadCover: vi.fn()
}));

vi.mock('#lib/catalog/api.js', () => ({ getBook: mocks.getBook }));
vi.mock('#lib/sync/client.js', () => ({ currentAccount: () => 1, offlineAvailable: mocks.offlineAvailable }));
vi.mock('#lib/sync/db.js', () => ({
	downloadedBooks: mocks.downloadedBooks,
	OfflineStorageError: class OfflineStorageError extends Error {}
}));
vi.mock('#lib/sync/library.js', () => ({
	cachedBookForDisplay: mocks.cachedBookForDisplay,
	loadBook: mocks.loadOfflineBook,
	loadCover: mocks.loadCover
}));

const { BookContext } = await import('./book-context.svelte.js');
const { OfflineStorageError } = await import('#lib/sync/db.js');

function makeBook(id: number, cover_url: string | null = null, can_edit = false): Book {
	return { id, title: `Book ${id}`, cover_url, can_edit } as Book;
}

function deferred<T>() {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => (resolve = done));
	return { promise, resolve };
}

beforeEach(() => {
	mocks.getBook.mockImplementation(async (id: number) => makeBook(id, `/api/v1/books/${id}/cover`, true));
	mocks.offlineAvailable.mockReturnValue(false);
	mocks.cachedBookForDisplay.mockResolvedValue(null);
	mocks.downloadedBooks.mockResolvedValue([]);
});

afterEach(() => {
	vi.clearAllMocks();
	vi.restoreAllMocks();
});

describe('BookContext', () => {
	it('rejects invalid IDs without a request', async () => {
		const context = new BookContext();
		await context.load('abc');
		expect(context.error).toBe(m['catalog.error.not_found']());
		expect(context.bookId).toBeNull();
		expect(context.loading).toBe(false);
		expect(mocks.getBook).not.toHaveBeenCalled();
	});

	it('loads online once per ID and uses the server can_edit flag', async () => {
		const context = new BookContext();
		await context.load('21');
		expect(context.book?.title).toBe('Book 21');
		expect(context.coverSource).toBe('/api/v1/books/21/cover');
		expect(context.offline).toBe(false);
		expect(context.canEditMetadata).toBe(true);
		await context.load('21');
		expect(mocks.getBook).toHaveBeenCalledTimes(1);
	});

	it('requests include_hidden for a hidden personal-shelf book and falls back when it is rejected', async () => {
		const context = new BookContext();
		await context.load('23', true);
		expect(mocks.getBook).toHaveBeenCalledWith(23, { includeHidden: true });

		mocks.getBook.mockRejectedValueOnce(new ApiError(403, 'Forbidden', ''));
		mocks.getBook.mockResolvedValueOnce(makeBook(24));
		await context.load('24', true);
		expect(context.book?.id).toBe(24);
		expect(mocks.getBook).toHaveBeenLastCalledWith(24);
	});

	it('suppresses stale responses', async () => {
		const first = deferred<Book>();
		mocks.getBook.mockImplementationOnce(() => first.promise);
		const context = new BookContext();
		const pending = context.load('1');
		await context.load('2');
		first.resolve(makeBook(1));
		await pending;
		expect(context.book?.id).toBe(2);
		expect(context.bookId).toBe(2);
	});

	it('keeps the book visible during a reload and maps errors', async () => {
		const context = new BookContext();
		await context.load('5');
		const next = deferred<Book>();
		mocks.getBook.mockImplementationOnce(() => next.promise);
		const reloading = context.reload();
		expect(context.book?.id).toBe(5);
		expect(context.loading).toBe(true);
		next.resolve({ ...makeBook(5), title: 'Renamed' });
		await reloading;
		expect(context.book?.title).toBe('Renamed');

		mocks.getBook.mockRejectedValueOnce(new ApiError(404, 'Not Found', ''));
		await context.reload();
		expect(context.book).toBeNull();
		expect(context.error).toBe(m['catalog.error.not_found']());
		mocks.getBook.mockRejectedValueOnce(new TypeError('offline'));
		await context.reload();
		expect(context.error).toBe(m['catalog.error.connection']());
	});

	it('shows a cached book before the online copy arrives', async () => {
		mocks.offlineAvailable.mockReturnValue(true);
		const network = deferred<{ book: Book; offline: boolean }>();
		mocks.cachedBookForDisplay.mockResolvedValue({
			book: makeBook(9, '/api/v1/books/9/cover'), cover: new Blob(['cover'])
		});
		mocks.loadOfflineBook.mockReturnValue(network.promise);
		vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:cached');
		const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
		const context = new BookContext();
		const pending = context.load('9');
		await vi.waitFor(() => expect(context.book?.id).toBe(9));
		expect(context.loading).toBe(false);
		expect(context.coverSource).toBe('blob:cached');
		network.resolve({ book: makeBook(9, '/api/v1/books/9/cover'), offline: false });
		await pending;
		expect(mocks.loadCover).not.toHaveBeenCalled();
		expect(context.coverSource).toBe('blob:cached');
		context.destroy();
		expect(revoke).toHaveBeenCalledWith('blob:cached');
	});

	it('loads offline books with object URL covers and revokes them', async () => {
		mocks.offlineAvailable.mockReturnValue(true);
		mocks.loadOfflineBook.mockImplementation(async (_account: number, id: number) => ({ book: makeBook(id, '/cover'), offline: true }));
		mocks.loadCover.mockResolvedValue(new Blob(['x'], { type: 'image/png' }));
		mocks.downloadedBooks.mockResolvedValue([{ book: { id: 7 }, fileIds: [70] }]);
		const create = vi.spyOn(URL, 'createObjectURL').mockReturnValueOnce('blob:one').mockReturnValueOnce('blob:two');
		const revoke = vi.spyOn(URL, 'revokeObjectURL').mockImplementation(() => undefined);
		const context = new BookContext();
		await context.load('7');
		expect(context.offline).toBe(true);
		expect(context.coverSource).toBe('blob:one');
		expect(context.savedFileIds).toEqual([70]);
		expect(context.canEditMetadata).toBe(false);
		await context.reload();
		expect(context.coverSource).toBe('blob:two');
		expect(revoke).toHaveBeenCalledWith('blob:one');
		context.destroy();
		expect(revoke).toHaveBeenCalledWith('blob:two');
		expect(create).toHaveBeenCalledTimes(2);

		mocks.loadOfflineBook.mockRejectedValueOnce(new OfflineStorageError('missing'));
		await context.reload();
		expect(context.error).toBe(m['offline.missing']());
	});

	it('reloads on matching book-state and shelf events only', async () => {
		const target = new EventTarget();
		const context = new BookContext();
		await context.load('3');
		const stop = context.listen(target as unknown as Window);
		target.dispatchEvent(new CustomEvent('pandalibrary-book-state-changed', { detail: { bookId: 4 } }));
		expect(mocks.getBook).toHaveBeenCalledTimes(1);
		target.dispatchEvent(new CustomEvent('pandalibrary-book-state-changed', { detail: { bookId: 3 } }));
		target.dispatchEvent(new CustomEvent('pandalibrary-shelves-changed'));
		expect(mocks.getBook).toHaveBeenCalledTimes(3);
		stop();
		target.dispatchEvent(new CustomEvent('pandalibrary-shelves-changed'));
		expect(mocks.getBook).toHaveBeenCalledTimes(3);
	});
});
