import { getBookState } from '#lib/reader/api.js';
import type { BookState, Highlight } from '#lib/reader/types.js';
import { currentAccount, offlineAvailable } from '#lib/sync/client.js';
import { readerState } from '#lib/sync/state.js';

/**
 * Server truth for one book, with queued offline edits replayed on top. Without offline storage
 * or a server answer the reader falls back to the local snapshot instead of failing the view.
 */
export async function loadBookState(bookId: number, offline = false): Promise<BookState> {
	if (!offlineAvailable()) return getBookState(bookId);
	if (offline || !navigator.onLine) return (await readerState(currentAccount(), bookId)).state;
	try {
		const state = await getBookState(bookId);
		return (await readerState(currentAccount(), bookId, { state, settings: [] })).state;
	} catch (cause) {
		if (cause instanceof TypeError) return (await readerState(currentAccount(), bookId)).state;
		throw cause;
	}
}

/** Live annotations of one book, as shown by the book-view tab and used to expand deletions. */
export async function loadHighlights(bookId: number, offline = false): Promise<Highlight[]> {
	return (await loadBookState(bookId, offline)).highlights;
}
