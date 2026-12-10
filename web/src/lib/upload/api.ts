import { ApiError, type ProblemDetails } from '#lib/api/client.js';

/** Minimal XMLHttpRequest surface, so tests can supply a fake. */
export interface UploadRequest {
	open(method: string, url: string): void;
	send(body: FormData): void;
	abort(): void;
	getResponseHeader(name: string): string | null;
	withCredentials: boolean;
	readonly status: number;
	readonly statusText: string;
	readonly responseText: string;
	readonly upload: { onprogress: ((event: ProgressEvent) => void) | null };
	onload: (() => void) | null;
	onerror: (() => void) | null;
	onabort: (() => void) | null;
	ontimeout: (() => void) | null;
}

function isProblemDetails(value: unknown): value is ProblemDetails {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) return false;
	const candidate = value as Record<string, unknown>;
	return (
		(candidate.type === undefined || typeof candidate.type === 'string') &&
		(candidate.title === undefined || typeof candidate.title === 'string') &&
		(candidate.status === undefined || typeof candidate.status === 'number') &&
		(candidate.detail === undefined || typeof candidate.detail === 'string') &&
		(candidate.instance === undefined || typeof candidate.instance === 'string')
	);
}

/** Mirrors the JSON client's problem parsing for an XMLHttpRequest response. */
export function apiErrorFromResponse(status: number, statusText: string, contentType: string | null, body: string): ApiError {
	const mediaType = contentType?.split(';', 1)[0].trim().toLowerCase();
	if (mediaType !== 'application/problem+json') return new ApiError(status, statusText, body);
	let parsed: unknown;
	try {
		parsed = JSON.parse(body);
	} catch {
		parsed = undefined;
	}
	if (!isProblemDetails(parsed)) {
		return new ApiError(status, statusText, body, undefined, `HTTP ${status}: invalid application/problem+json response`);
	}
	return new ApiError(status, statusText, body, parsed);
}

/** `POST /api/v1/uploads`: one file, fixed target library. */
export const UPLOAD_PATH = '/api/v1/uploads';

export interface UploadLimitDetails {
	readonly scope: string;
	readonly window: string;
	readonly limit: number;
	readonly used: number;
	readonly requested: number;
	readonly retry_after: number;
}

/** What the server did with an accepted upload. */
export interface UploadOutcome {
	/** A reader submission waiting for administrator review. */
	readonly pending_review: boolean;
	readonly submission_id: number | null;
	readonly import_job_id: number | null;
}

export interface UploadFileOptions {
	readonly signal?: AbortSignal;
	readonly onprogress?: (loaded: number, total: number | null) => void;
	readonly createRequest?: () => UploadRequest;
}

function abortError(): DOMException {
	return new DOMException('The upload was aborted.', 'AbortError');
}

function positiveID(value: unknown): number | null {
	return typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : null;
}

/** Reads the structured 429 details the upload dialog shows. */
export function uploadLimitFromError(error: unknown): UploadLimitDetails | null {
	if (!(error instanceof ApiError) || error.status !== 429) return null;
	const problem = error.problem as Record<string, unknown> | undefined;
	if (!problem || problem.code !== 'upload_limit_exceeded') return null;
	const number = (key: string) => (typeof problem[key] === 'number' ? (problem[key] as number) : 0);
	return {
		scope: typeof problem.scope === 'string' ? problem.scope : '',
		window: typeof problem.window === 'string' ? problem.window : '',
		limit: number('limit'),
		used: number('used'),
		requested: number('requested'),
		retry_after: number('retry_after')
	};
}

/**
 * Uploads one file to a fixed library. XMLHttpRequest keeps upload progress visible;
 * HTTP failures reject with `ApiError`, network failures with `TypeError`, and an
 * aborted request with `AbortError`.
 */
export function uploadToLibrary(libraryID: number, file: File, options: UploadFileOptions = {}): Promise<UploadOutcome> {
	const { signal, onprogress, createRequest = () => new XMLHttpRequest() as unknown as UploadRequest } = options;
	return new Promise<UploadOutcome>((resolve, reject) => {
		if (signal?.aborted) {
			reject(abortError());
			return;
		}
		const request = createRequest();
		const onAbortSignal = () => request.abort();
		const settle = (action: () => void) => {
			signal?.removeEventListener('abort', onAbortSignal);
			action();
		};

		request.open('POST', UPLOAD_PATH);
		request.withCredentials = true;
		request.upload.onprogress = (event) => onprogress?.(event.loaded, event.lengthComputable ? event.total : null);
		request.onload = () =>
			settle(() => {
				if (request.status < 200 || request.status >= 300) {
					reject(apiErrorFromResponse(request.status, request.statusText, request.getResponseHeader('content-type'), request.responseText));
					return;
				}
				try {
					const body = JSON.parse(request.responseText) as {
						submission?: { id?: unknown };
						item?: { id?: unknown };
						import_job_id?: unknown;
					};
					const submission = positiveID(body.submission?.id);
					if (submission !== null) {
						resolve({ pending_review: true, submission_id: submission, import_job_id: null });
						return;
					}
					if (!body.item) throw new Error('missing item');
					resolve({ pending_review: false, submission_id: null, import_job_id: positiveID(body.import_job_id) });
				} catch {
					reject(new ApiError(request.status, request.statusText, request.responseText, undefined, `HTTP ${request.status}: invalid upload response`));
				}
			});
		request.onerror = () => settle(() => reject(new TypeError('Network request failed')));
		request.ontimeout = request.onerror;
		request.onabort = () => settle(() => reject(abortError()));
		signal?.addEventListener('abort', onAbortSignal, { once: true });

		const form = new FormData();
		form.append('library_id', String(libraryID));
		form.append('file', file, file.name);
		request.send(form);
	});
}
