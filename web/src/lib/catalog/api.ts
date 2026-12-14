import { api, ApiError } from '#lib/api/client.js';
import type { Shelf } from '#lib/shelves/types.js';
import type {
	Book,
	BookFilters,
	BookSort,
	CatalogEntity,
	EntityKind,
	Library,
	Page
} from './types.js';

export const DEFAULT_PAGE_SIZE = 50;
export const MAX_PAGE_SIZE = 100;

export interface PageOptions {
	readonly cursor?: string | null;
	readonly limit?: number;
}

function pageParams(options: PageOptions = {}): URLSearchParams {
	const limit = Math.max(1, Math.min(options.limit ?? DEFAULT_PAGE_SIZE, MAX_PAGE_SIZE));
	const params = new URLSearchParams({ limit: String(limit) });
	if (options.cursor !== undefined && options.cursor !== null) {
		params.set('cursor', options.cursor);
	}
	return params;
}

export function buildPagePath(path: string, options: PageOptions = {}): string {
	return `${path}?${pageParams(options).toString()}`;
}

export function buildBooksPath(
	filters: BookFilters,
	sort: BookSort,
	options: PageOptions = {}
): string {
	return buildBookQueryPath('/books', filters, sort, options);
}

export function buildBookQueryPath(
	path: string,
	filters: BookFilters,
	sort: BookSort,
	options: PageOptions = {}
): string {
	const params = pageParams(options);
	params.set('sort', sort);
	for (const key of ['library_id', 'author_id', 'series_id', 'tag_id'] as const) {
		const value = filters[key];
		if (value !== undefined) params.set(key, String(value));
	}
	if (filters.reading_status) params.set('reading_status', filters.reading_status);
	if (filters.include_hidden) params.set('include_hidden', '1');
	return `${path}?${params.toString()}`;
}

export async function listLibraries(options: PageOptions = {}, signal?: AbortSignal): Promise<Page<Library>> {
	return api.request(buildPagePath('/libraries', options), { signal });
}

export async function listAllLibraries(signal?: AbortSignal): Promise<Library[]> {
	const libraries: Library[] = [];
	const seen = new Set<string>();
	let cursor: string | null = null;
	do {
		const page = await listLibraries({ cursor, limit: MAX_PAGE_SIZE }, signal);
		libraries.push(...page.items);
		cursor = page.next_cursor;
		if (cursor !== null) {
			if (seen.has(cursor)) throw new Error('The libraries API returned a repeated pagination cursor.');
			seen.add(cursor);
		}
	} while (cursor !== null);
	return libraries;
}

export async function getLibrary(id: number): Promise<Library> {
	const response = await api.request<{ library: Library }>(`/libraries/${id}`);
	return response.library;
}

export async function listBooks(
	filters: BookFilters,
	sort: BookSort,
	options: PageOptions = {}
): Promise<Page<Book>> {
	return api.request(buildBooksPath(filters, sort, options));
}

export async function getBook(
	id: number,
	{ includeHidden = false, signal }: { includeHidden?: boolean; signal?: AbortSignal } = {}
): Promise<Book> {
	const path = includeHidden ? `/books/${id}?include_hidden=1` : `/books/${id}`;
	const response = await api.request<{ book: Book }>(path, signal === undefined ? {} : { signal });
	return response.book;
}

export interface CopyBookSubmission {
	readonly id: number;
	readonly book_id: number;
	readonly status: string;
	readonly title: string;
}

export interface CopyBookResult {
	readonly status: 'copied' | 'exists' | 'pending_review' | 'published';
	readonly book?: Book;
	readonly book_id?: number;
	readonly submission?: CopyBookSubmission;
}

/** Copies a public book into the private library, or offers a private-book copy. */
export async function copyBook(bookId: number, signal?: AbortSignal): Promise<CopyBookResult> {
	const response = await api.request<CopyBookResult>(`/books/${bookId}/copy`, {
		method: 'POST',
		body: {},
		...(signal === undefined ? {} : { signal })
	});
	if (response?.status === 'copied') {
		if (!response.book || response.book.id === bookId || response.book.visibility !== 'private') {
			throw new Error('The server returned an invalid copied book.');
		}
		return response;
	}
	if (response?.status === 'exists') {
		if (!Number.isSafeInteger(response.book_id) || (response.book_id ?? 0) <= 0) {
			throw new Error('The server returned an invalid existing book.');
		}
		return response;
	}
	if (response?.status === 'pending_review' || response?.status === 'published') {
		if (!response.submission || !Number.isSafeInteger(response.submission.id) || response.submission.id <= 0) {
			throw new Error('The server returned an invalid copy submission.');
		}
		return response;
	}
	throw new Error('The server returned an invalid copy response.');
}

export async function deleteBook(bookId: number, signal?: AbortSignal): Promise<void> {
	const response = await api.request<{ deleted: boolean }>(`/books/${bookId}`, {
		method: 'DELETE',
		...(signal === undefined ? {} : { signal })
	});
	if (response?.deleted !== true) throw new Error('The server did not confirm the book deletion.');
}

/** Archives one book as an administrator; archived books leave every library and search. */
export async function archiveBook(bookId: number, signal?: AbortSignal): Promise<void> {
	await api.request<{ archived?: boolean }>(`/admin/books/${bookId}/archive`, {
		method: 'POST',
		...(signal === undefined ? {} : { signal })
	});
}

/** Returns one archived book to the catalog. */
export async function unarchiveBook(bookId: number, signal?: AbortSignal): Promise<void> {
	await api.request<{ archived?: boolean }>(`/admin/books/${bookId}/unarchive`, {
		method: 'POST',
		...(signal === undefined ? {} : { signal })
	});
}

export interface BulkBookOutcome {
	readonly succeeded: number[];
	readonly failed: number[];
}

function uniqueBookIDs(bookIds: readonly number[]): number[] {
	return [...new Set(bookIds.filter((id) => Number.isSafeInteger(id) && id > 0))];
}

export async function copyBooks(
	bookIds: readonly number[],
	signal?: AbortSignal
): Promise<BulkBookOutcome> {
	const succeeded: number[] = [];
	const failed: number[] = [];
	const ids = uniqueBookIDs(bookIds);
	for (const [index, id] of ids.entries()) {
		if (signal?.aborted) {
			failed.push(...ids.slice(index));
			break;
		}
		try {
			const result = await copyBook(id, signal);
			if (result.status === 'copied' || result.status === 'exists' || result.status === 'pending_review' || result.status === 'published') {
				succeeded.push(id);
			} else {
				failed.push(id);
			}
		} catch (cause) {
			// A book the public library already holds reached the requested state.
			if (cause instanceof ApiError && cause.problem?.code === 'already_in_public_library') {
				succeeded.push(id);
				continue;
			}
			failed.push(id);
		}
	}
	return { succeeded, failed };
}

export async function deleteBooks(bookIds: readonly number[], signal?: AbortSignal): Promise<BulkBookOutcome> {
	const succeeded: number[] = [];
	const failed: number[] = [];
	const ids = uniqueBookIDs(bookIds);
	for (const [index, id] of ids.entries()) {
		if (signal?.aborted) {
			failed.push(...ids.slice(index));
			break;
		}
		try {
			await deleteBook(id, signal);
			succeeded.push(id);
		} catch {
			failed.push(id);
		}
	}
	return { succeeded, failed };
}

export async function archiveBooks(bookIds: readonly number[], signal?: AbortSignal): Promise<BulkBookOutcome> {
	const succeeded: number[] = [];
	const failed: number[] = [];
	const ids = uniqueBookIDs(bookIds);
	for (const [index, id] of ids.entries()) {
		if (signal?.aborted) {
			failed.push(...ids.slice(index));
			break;
		}
		try {
			await archiveBook(id, signal);
			succeeded.push(id);
		} catch {
			failed.push(id);
		}
	}
	return { succeeded, failed };
}

/** Hides one book on the viewer's personal shelf. Public-library books are rejected by the server. */
export async function hideBook(bookId: number, signal?: AbortSignal): Promise<void> {
	await api.request<{ hidden: boolean }>(`/books/${bookId}/hidden`, {
		method: 'PUT',
		...(signal === undefined ? {} : { signal })
	});
}

/** Unhides one book on the viewer's personal shelf. */
export async function unhideBook(bookId: number, signal?: AbortSignal): Promise<void> {
	await api.request<{ hidden: boolean }>(`/books/${bookId}/hidden`, {
		method: 'DELETE',
		...(signal === undefined ? {} : { signal })
	});
}

export interface PersonalShelfInfo {
	readonly library: Library;
	/** Whether this browser session unlocked the private shelf. */
	readonly unlocked: boolean;
}

/** Reads the viewer's personal library and its session unlock state. */
export async function personalShelfInfo(signal?: AbortSignal): Promise<PersonalShelfInfo> {
	const response = await api.request<PersonalShelfInfo>(
		'/me/private-shelf',
		signal === undefined ? {} : { signal }
	);
	if (!response?.library || typeof response.unlocked !== 'boolean') {
		throw new Error('The server returned invalid private-shelf data.');
	}
	return response;
}

export async function unlockPersonalShelf(password: string): Promise<void> {
	const response = await api.request<{ unlocked: boolean }>('/me/private-shelf/unlock', {
		method: 'POST',
		body: { password }
	});
	if (response?.unlocked !== true) throw new Error('The server did not unlock the private shelf.');
}

export async function lockPersonalShelf(): Promise<void> {
	await api.request('/me/private-shelf/lock', { method: 'POST' });
}

/** Storage counters for the viewer's private shelf; trashed and staging files count toward totals. */
export interface PersonalShelfUsage {
	readonly books: number;
	readonly files: number;
	readonly bytes: number;
	readonly trashed_books: number;
	readonly trashed_files: number;
	readonly trashed_bytes: number;
	readonly staging_files: number;
	readonly staging_bytes: number;
	readonly total_files: number;
	readonly total_bytes: number;
}

/** Configured private-shelf quotas; `0` means unlimited. */
export interface PersonalShelfLimits {
	readonly version: number;
	readonly max_books: number;
	readonly max_files: number;
	readonly max_bytes: number;
}

export interface PersonalShelfStorage {
	readonly usage: PersonalShelfUsage;
	readonly limits: PersonalShelfLimits;
}

/** Reads private-shelf usage and quota limits. */
export async function personalShelfStorage(signal?: AbortSignal): Promise<PersonalShelfStorage> {
	return api.request<PersonalShelfStorage>(
		'/me/private-shelf/storage',
		signal === undefined ? {} : { signal }
	);
}

/** Hides each personal-shelf book with its own request so one failure never aborts the batch. */
export async function hideBooks(bookIds: readonly number[], signal?: AbortSignal): Promise<BulkBookOutcome> {
	const succeeded: number[] = [];
	const failed: number[] = [];
	const ids = uniqueBookIDs(bookIds);
	for (const [index, id] of ids.entries()) {
		if (signal?.aborted) {
			failed.push(...ids.slice(index));
			break;
		}
		try {
			await hideBook(id, signal);
			succeeded.push(id);
		} catch {
			failed.push(id);
		}
	}
	return { succeeded, failed };
}

/** Lists the viewer-visible manual shelves (including Favorites) that contain a book. */
export async function getBookShelves(bookId: number, signal?: AbortSignal): Promise<Shelf[]> {
	const response = await api.request<{ shelves: Shelf[] }>(
		`/books/${bookId}/shelves`,
		signal === undefined ? {} : { signal }
	);
	return response.shelves;
}

export async function listEntities(
	kind: EntityKind,
	options: PageOptions = {}
): Promise<Page<CatalogEntity>> {
	return api.request(buildPagePath(`/${kind}`, options));
}

export async function getEntity(kind: EntityKind, id: number): Promise<CatalogEntity> {
	const key = kind === 'authors' ? 'author' : kind === 'series' ? 'series' : 'tag';
	const response = await api.request<Record<string, CatalogEntity>>(`/${kind}/${id}`);
	return response[key];
}

export async function listAllEntities(kind: EntityKind): Promise<CatalogEntity[]> {
	const entities: CatalogEntity[] = [];
	const seenCursors = new Set<string>();
	let cursor: string | null = null;
	do {
		const page = await listEntities(kind, { cursor, limit: MAX_PAGE_SIZE });
		entities.push(...page.items);
		cursor = page.next_cursor;
		if (cursor !== null) {
			if (seenCursors.has(cursor)) {
				throw new Error(`The ${kind} API returned a repeated pagination cursor.`);
			}
			seenCursors.add(cursor);
		}
	} while (cursor !== null);
	return entities;
}
