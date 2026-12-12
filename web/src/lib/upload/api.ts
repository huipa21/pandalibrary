import { ApiError, api, type ProblemDetails } from '#lib/api/client.js';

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

/** One existing book the paused upload may be attached to. */
export interface UploadCandidate {
	readonly book_id: number;
	readonly title: string;
	readonly library_id: number;
	readonly library_name: string;
	readonly score: number;
}

/** Why an accepted upload is paused until the reader chooses what happens to it. */
export interface UploadDecision {
	readonly kind: 'restore' | 'candidates';
	readonly item_id: number;
	readonly book_id?: number;
	readonly book_title?: string;
	readonly library_name?: string;
	/** False when the reader may not attach the upload to an existing book (e.g. a public-library submission). */
	readonly can_attach?: boolean;
	readonly candidates?: readonly UploadCandidate[];
}

/** A non-blocking remark about an accepted upload; the file still imported. */
export interface UploadContentNotice {
	readonly kind: 'cross_library';
	readonly book_id: number;
	readonly book_title: string;
	readonly library_name: string;
}

/** What the server did with an accepted upload. */
export interface UploadOutcome {
	/** A reader submission waiting for administrator review. */
	readonly pending_review: boolean;
	readonly submission_id: number | null;
	readonly import_job_id: number | null;
	/** Set when the upload waits for the reader to restore, attach or discard it. */
	readonly decision: UploadDecision | null;
	/** Set when the file imported but the same content already exists elsewhere. */
	readonly notice: UploadContentNotice | null;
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

function text(value: unknown): string | undefined {
	return typeof value === 'string' ? value : undefined;
}

function uploadCandidate(value: unknown): UploadCandidate | null {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) return null;
	const record = value as Record<string, unknown>;
	const bookID = positiveID(record.book_id);
	const libraryID = positiveID(record.library_id);
	const title = text(record.title);
	const libraryName = text(record.library_name);
	if (bookID === null || libraryID === null || title === undefined || libraryName === undefined) return null;
	return {
		book_id: bookID,
		title,
		library_id: libraryID,
		library_name: libraryName,
		score: typeof record.score === 'number' && Number.isFinite(record.score) ? record.score : 0
	};
}

/** Reads the 202 decision body; anything malformed is ignored so the upload still counts as accepted. */
export function uploadDecision(value: unknown): UploadDecision | null {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) return null;
	const record = value as Record<string, unknown>;
	if (record.kind !== 'restore' && record.kind !== 'candidates') return null;
	const itemID = positiveID(record.item_id);
	if (itemID === null) return null;
	const bookID = positiveID(record.book_id);
	const bookTitle = text(record.book_title);
	const libraryName = text(record.library_name);
	const candidates = Array.isArray(record.candidates)
		? record.candidates.map(uploadCandidate).filter((entry): entry is UploadCandidate => entry !== null)
		: undefined;
	return {
		kind: record.kind,
		item_id: itemID,
		...(bookID === null ? {} : { book_id: bookID }),
		...(bookTitle === undefined ? {} : { book_title: bookTitle }),
		...(libraryName === undefined ? {} : { library_name: libraryName }),
		...(typeof record.can_attach === 'boolean' ? { can_attach: record.can_attach } : {}),
		...(candidates === undefined ? {} : { candidates })
	};
}

/** Reads the non-blocking notice of an accepted upload; malformed notices are ignored. */
export function uploadContentNotice(value: unknown): UploadContentNotice | null {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) return null;
	const record = value as Record<string, unknown>;
	if (record.kind !== 'cross_library') return null;
	const bookID = positiveID(record.book_id);
	const bookTitle = text(record.book_title);
	const libraryName = text(record.library_name);
	if (bookID === null || bookTitle === undefined || libraryName === undefined) return null;
	return { kind: 'cross_library', book_id: bookID, book_title: bookTitle, library_name: libraryName };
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
						decision?: unknown;
						notice?: unknown;
					};
					const submission = positiveID(body.submission?.id);
					if (submission !== null) {
						resolve({ pending_review: true, submission_id: submission, import_job_id: null, decision: null, notice: null });
						return;
					}
					if (!body.item) throw new Error('missing item');
					resolve({
						pending_review: false,
						submission_id: null,
						import_job_id: positiveID(body.import_job_id),
						decision: uploadDecision(body.decision),
						notice: uploadContentNotice(body.notice)
					});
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

/** Resolves a paused upload by attaching it to a book, importing it, or discarding it. */
export async function decideUpload(
	itemID: number,
	action: 'attach' | 'new' | 'discard',
	attachBookID?: number
): Promise<{ import_job_id: number | null }> {
	const body: Record<string, string | number> = { action };
	if (attachBookID !== undefined) body.attach_book_id = attachBookID;
	const response = await api.request<{ import_job_id?: unknown } | undefined>(`${UPLOAD_PATH}/${itemID}/decision`, {
		method: 'POST',
		body
	});
	return { import_job_id: positiveID(response?.import_job_id) };
}

/** Restores the removed book a paused upload matches. */
export async function restoreUpload(itemID: number): Promise<{ book_id: number; book_file_id: number }> {
	const response = await api.request<{ book_id?: unknown; book_file_id?: unknown }>(`${UPLOAD_PATH}/${itemID}/restore`, {
		method: 'POST'
	});
	const bookID = positiveID(response?.book_id);
	const fileID = positiveID(response?.book_file_id);
	if (bookID === null || fileID === null) throw new Error('The server returned an invalid restore response.');
	return { book_id: bookID, book_file_id: fileID };
}
