import { ApiError, api, type JsonValue } from '#lib/api/client.js';

export interface LocalProgressPayload {
	readonly book_id: number;
	readonly book_file_id?: number;
	readonly percentage: number;
	readonly locator: JsonValue | null;
	readonly device: string;
	readonly device_id: string;
	readonly updated_at: number;
	readonly rev: number;
	readonly sessions?: Array<{ started_at: number; ended_at: number }>;
}

export interface LocalProgress {
	readonly book_id: number;
	readonly book_file_id: number | null;
	readonly percentage: number;
	readonly locator: JsonValue | null;
	readonly device: string;
	readonly device_id: string;
	readonly updated_at: string;
	readonly rev: number;
}

export interface BookByHashResponse {
	readonly book_id: number;
	readonly book_file_id: number;
	readonly title: string;
	readonly authors: string[];
	readonly format: string;
	readonly library_id: number;
	readonly cover_url: string | null;
	readonly visibility_check_passed: true;
	readonly progress: LocalProgress | null;
}

export interface BookMatchResult {
	readonly book_id: number;
	readonly title: string;
	readonly authors: string[];
	readonly cover_url: string | null;
	readonly format: string;
	readonly library: { readonly id: number; readonly name: string; readonly personal: boolean };
}

/** Resolves a local file hash; an unknown or invisible book is deliberately null. */
export async function lookupBookByHash(sha256: string, signal?: AbortSignal): Promise<BookByHashResponse | null> {
	try {
		return await api.request<BookByHashResponse>(`/books/by-hash/${sha256}`, { signal, cache: 'no-store' });
	} catch (error) {
		if (error instanceof ApiError && error.status === 404) return null;
		throw error;
	}
}

export async function matchLibraryBooks(query: string, signal?: AbortSignal): Promise<BookMatchResult[]> {
	const response = await api.request<{ results: BookMatchResult[] }>(`/books/match?q=${encodeURIComponent(query)}`, { signal, cache: 'no-store' });
	return response.results;
}

export async function postLocalProgress(payload: LocalProgressPayload, signal?: AbortSignal): Promise<LocalProgress> {
	return api.request<LocalProgress>('/reading/progress', { method: 'POST', body: payload as unknown as JsonValue, signal, cache: 'no-store' });
}
