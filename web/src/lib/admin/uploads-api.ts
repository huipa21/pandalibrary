import { api, type JsonValue } from '#lib/api/client.js';

export type UploadStatus =
	| 'pending_review'
	| 'importing'
	| 'imported'
	| 'rejected'
	| 'failed'
	| 'duplicate'
	| 'deleted'
	| 'received';

/** Raw approval_state of an upload event, as persisted on its submission (not the normalized review_state). */
export type UploadApprovalState = 'pending_review' | 'approving' | 'rejected' | 'deleted' | 'legacy' | '';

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
	/** Raw approval_state; empty for events without a submission. */
	readonly approval_state: UploadApprovalState;
	/** Username of the reviewer, empty when the server could not resolve it. */
	readonly reviewed_by: string;
	readonly reviewed_at: string | null;
	readonly created_at: string;
}

export interface UploadHistoryPage {
	readonly items: UploadEvent[];
	readonly next_cursor: string | null;
}

/** Review states the admin UI shows; the internal 'approving' state folds into 'approved'. */
export type ReviewState = 'pending' | 'approved' | 'rejected';

/** Maps the persisted approval state to the three admin review states. */
export function reviewState(approvalState: string): ReviewState {
	switch (approvalState) {
		case 'rejected':
			return 'rejected';
		case 'approving':
		case 'legacy':
			return 'approved';
		default:
			return 'pending';
	}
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
	/** Username of the uploader, when the server could resolve it. */
	readonly submitter: string | null;
	/** Another pending submission whose file is byte-identical, when known. */
	readonly duplicate_of_item_id: number | null;
	/** Title of that submission; the server falls back to its file name when the title is empty. */
	readonly duplicate_of_title: string;
	/** Username of that submission's uploader, empty when unknown. */
	readonly duplicate_of_submitter: string;
	readonly review_state: ReviewState;
	readonly status: string;
	readonly error: string | null;
	readonly created_at: string;
}

/** Wire shape returned by the API; approval_state is normalized before use. */
interface SubmissionWire extends Omit<Submission, 'review_state'> {
	readonly approval_state: string;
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

export async function listSubmissions(
	options: { cursor?: string | null; q?: string; limit?: number } = {},
	signal?: AbortSignal
): Promise<{ items: Submission[]; next_cursor: string | null }> {
	const params = new URLSearchParams({ limit: String(options.limit ?? 50) });
	if (options.cursor) params.set('cursor', options.cursor);
	if (options.q) params.set('q', options.q);
	const page = await api.request<{ items: SubmissionWire[]; next_cursor: string | null }>(
		`/admin/uploads/submissions?${params.toString()}`,
		{ signal }
	);
	return {
		items: page.items.map(({ approval_state, ...item }) => ({ ...item, review_state: reviewState(approval_state) })),
		next_cursor: page.next_cursor
	};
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
