import { api } from '#lib/api/client.js';
import { buildPagePath, type BulkBookOutcome } from '#lib/catalog/api.js';
import type { Book, Page } from '#lib/catalog/types.js';

/** A book the viewer hid from their own library; `hidden_at` is the RFC3339 time the hide was recorded. */
export interface HiddenBook extends Book {
	readonly hidden_at: string;
}

export interface HiddenBooksOptions {
	readonly cursor?: string;
	readonly limit?: number;
	readonly signal?: AbortSignal;
}

export function listHiddenBooks(options: HiddenBooksOptions = {}): Promise<Page<HiddenBook>> {
	return api.request(buildPagePath('/hidden-books', options), { signal: options.signal });
}

export async function hideBook(bookID: number): Promise<void> {
	await api.request<{ hidden: boolean }>(`/books/${bookID}/hidden`, { method: 'PUT' });
}

export async function unhideBook(bookID: number): Promise<void> {
	await api.request<{ hidden: boolean }>(`/books/${bookID}/hidden`, { method: 'DELETE' });
}

/** Hides each book with its own request so one failure never aborts the batch. */
export async function hideBooks(bookIDs: readonly number[], signal?: AbortSignal): Promise<BulkBookOutcome> {
	const succeeded: number[] = [];
	const failed: number[] = [];
	const ids = [...new Set(bookIDs.filter((id) => Number.isSafeInteger(id) && id > 0))];
	for (const [index, id] of ids.entries()) {
		if (signal?.aborted) {
			failed.push(...ids.slice(index));
			break;
		}
		try {
			await hideBook(id);
			succeeded.push(id);
		} catch {
			failed.push(id);
		}
	}
	return { succeeded, failed };
}
