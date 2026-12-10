import { api, type JsonValue } from '#lib/api/client.js';

export type UploadStatus =
	| 'pending_review'
	| 'importing'
	| 'imported'
	| 'rejected'
	| 'failed'
	| 'duplicate'
	| 'received';

export interface UploadEvent {
	readonly id: number;
	readonly user_id: number;
	readonly username: string;
	readonly scope: 'public' | 'personal';
	readonly status: UploadStatus;
	readonly title: string;
	readonly file_name: string;
	readonly size_bytes: number;
	readonly submission_id: number | null;
	readonly import_job_id: number | null;
	readonly book_id: number | null;
	readonly created_at: string;
}

export interface UploadHistoryPage {
	readonly items: UploadEvent[];
	readonly next_cursor: string | null;
}

export interface Submission {
	readonly id: number;
	readonly file_name: string;
	readonly format: string | null;
	readonly size_bytes: number;
	readonly title: string;
	readonly authors: string[];
	readonly language: string | null;
	readonly series: string | null;
	readonly has_cover: boolean;
	readonly cover_url: string | null;
	readonly added_by: number | null;
	readonly approval_state: string;
	readonly status: string;
	readonly error: string | null;
	readonly created_at: string;
}

export interface WindowLimit {
	readonly books: number;
	readonly size_mib: number;
}

export interface ScopeLimits {
	readonly hour: WindowLimit;
	readonly six_hour: WindowLimit;
}

export interface UploadLimits {
	readonly version: number;
	readonly public: ScopeLimits;
	readonly personal: ScopeLimits;
	readonly pending_review_max: number;
}

export function listUploads(
	options: { cursor?: string | null; q?: string; limit?: number } = {},
	signal?: AbortSignal
): Promise<UploadHistoryPage> {
	const params = new URLSearchParams({ limit: String(options.limit ?? 50) });
	if (options.cursor) params.set('cursor', options.cursor);
	if (options.q) params.set('q', options.q);
	return api.request<UploadHistoryPage>(`/admin/uploads/history?${params.toString()}`, { signal });
}

export function listSubmissions(
	options: { cursor?: string | null; q?: string; limit?: number } = {},
	signal?: AbortSignal
): Promise<{ items: Submission[]; next_cursor: string | null }> {
	const params = new URLSearchParams({ limit: String(options.limit ?? 50) });
	if (options.cursor) params.set('cursor', options.cursor);
	if (options.q) params.set('q', options.q);
	return api.request<{ items: Submission[]; next_cursor: string | null }>(
		`/admin/uploads/submissions?${params.toString()}`,
		{ signal }
	);
}

export function approveSubmission(id: number): Promise<{ results: unknown[] }> {
	return api.request<{ results: unknown[] }>(`/admin/uploads/submissions/${id}/approve`, { method: 'POST' });
}

export function approveSubmissions(ids: number[]): Promise<{ results: unknown[] }> {
	return api.request<{ results: unknown[] }>('/admin/uploads/approve', { method: 'POST', body: { ids } });
}

export function rejectSubmission(id: number, reason: string): Promise<{ ok: boolean }> {
	return api.request<{ ok: boolean }>(`/admin/uploads/submissions/${id}/reject`, {
		method: 'POST',
		body: { reason }
	});
}

export function deleteSubmission(id: number): Promise<void> {
	return api.request<void>(`/admin/uploads/submissions/${id}`, { method: 'DELETE' });
}

export function getUploadLimits(signal?: AbortSignal): Promise<{ limits: UploadLimits }> {
	return api.request<{ limits: UploadLimits }>('/admin/uploads/limits', { signal });
}

export function updateUploadLimits(limits: UploadLimits): Promise<{ limits: UploadLimits }> {
	return api.request<{ limits: UploadLimits }>('/admin/uploads/limits', {
		method: 'PUT',
		body: limits as unknown as { [key: string]: JsonValue }
	});
}

export function submissionFileURL(id: number): string {
	return `/api/v1/admin/uploads/submissions/${id}/file`;
}
