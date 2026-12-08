import { api } from '#lib/api/client.js';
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

export async function getBook(id: number): Promise<Book> {
	const response = await api.request<{ book: Book }>(`/books/${id}`);
	return response.book;
}

export async function moveBook(bookId: number, libraryId: number, signal?: AbortSignal): Promise<Book> {
	const response = await api.request<{ book: Book }>(`/books/${bookId}`, {
		method: 'PATCH',
		body: { library_id: libraryId },
		...(signal === undefined ? {} : { signal })
	});
	if (!response?.book || response.book.id !== bookId || response.book.library_id !== libraryId) {
		throw new Error('The server returned an invalid moved book.');
	}
	return response.book;
}

export async function deleteBook(bookId: number, signal?: AbortSignal): Promise<void> {
	const response = await api.request<{ deleted: boolean }>(`/books/${bookId}`, {
		method: 'DELETE',
		...(signal === undefined ? {} : { signal })
	});
	if (response?.deleted !== true) throw new Error('The server did not confirm the book deletion.');
}

export interface BulkBookOutcome {
	readonly succeeded: number[];
	readonly failed: number[];
}

function uniqueBookIDs(bookIds: readonly number[]): number[] {
	return [...new Set(bookIds.filter((id) => Number.isSafeInteger(id) && id > 0))];
}

export async function moveBooks(
	bookIds: readonly number[],
	libraryId: number,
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
			await moveBook(id, libraryId, signal);
			succeeded.push(id);
		} catch {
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
