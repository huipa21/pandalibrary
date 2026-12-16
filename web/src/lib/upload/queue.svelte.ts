import { ApiError } from '#lib/api/client.js';
import * as m from '#lib/paraglide/messages.js';
import { pushToast } from '#lib/ui/toast.svelte.js';
import { decideUpload, restoreUpload, uploadLimitFromError, uploadToLibrary, type UploadContentNotice, type UploadDecision, type UploadLimitDetails } from '#lib/upload/api.js';
import { notifyUploadChanged } from '#lib/upload/events.js';
import { MAX_UPLOAD_BYTES, SUPPORTED_EXTENSIONS, UPLOAD_ACCEPT, hasSupportedExtension } from './checks.js';

export { MAX_UPLOAD_BYTES, SUPPORTED_EXTENSIONS, UPLOAD_ACCEPT, hasSupportedExtension };

export const UPLOAD_CONCURRENCY = 2;

export type UploadRowStatus = 'pending' | 'uploading' | 'done' | 'error';

export type UploadErrorKind =
	| 'duplicate_book'
	| 'duplicate_item'
	| 'duplicate'
	| 'too_large'
	| 'quota'
	| 'limit'
	| 'unsupported'
	| 'invalid'
	| 'unauthorized'
	| 'forbidden'
	| 'maintenance'
	| 'network'
	| 'server'
	| 'decision_failed'
	| 'unknown';

export interface UploadRow {
	readonly id: number;
	readonly key: string;
	readonly file: File;
	status: UploadRowStatus;
	/** Bytes sent and request size reported by the last progress event. */
	loaded: number;
	total: number;
	error: UploadErrorKind | null;
	/** Book or Bookheap item id for duplicate errors. */
	duplicateOf: number | null;
	/** Per-item code when a private upload stayed in the heap because its import was not queued. */
	importError: string | null;
	/** Whether the accepted upload waits for review, was queued for import, or needs a decision. */
	outcome: 'pending_review' | 'queued' | 'decision' | null;
	jobID: number | null;
	/** Restore or candidate choice the server offered for a paused upload. */
	decision: UploadDecision | null;
	/** Non-blocking remark for an accepted upload, e.g. the same content in another library. */
	contentNotice: UploadContentNotice | null;
	/** True while a decision request for this row is in flight. */
	busy: boolean;
	/** Structured 429 details for `limit` failures. */
	limit: UploadLimitDetails | null;
}

export interface UploadNotice {
	readonly unsupported: string[];
	readonly tooLarge: string[];
	/** Dropped directories and non-file items. */
	readonly ignored: number;
}

export interface AddResult {
	readonly added: number;
	readonly duplicates: number;
	readonly unsupported: string[];
	readonly tooLarge: string[];
}

export interface UploadResult {
	readonly pending_review?: boolean;
	readonly submission_id?: number | null;
	readonly import_job_id?: number | null;
	readonly decision?: UploadDecision | null;
	readonly notice?: UploadContentNotice | null;
	readonly assignment_error?: string | null;
}

export type Uploader = (
	file: File,
	options: {
		signal: AbortSignal;
		onprogress: (loaded: number, total: number | null) => void;
	}
) => Promise<UploadResult>;

export interface UploadQueueOptions {
	readonly upload: Uploader;
	readonly notify?: () => void;
	readonly concurrency?: number;
	readonly maxBytes?: number;
}

export function fileKey(file: Pick<File, 'name' | 'size' | 'lastModified'>): string {
	return `${file.name}\u0000${file.size}\u0000${file.lastModified}`;
}


export function formatBytes(bytes: number, locale?: string): string {
	if (bytes < 1024) return `${bytes} B`;
	const units = ['KB', 'MB', 'GB', 'TB'];
	let size = bytes / 1024;
	let unit = 0;
	while (size >= 1024 && unit < units.length - 1) {
		size /= 1024;
		unit += 1;
	}
	return `${new Intl.NumberFormat(locale, { maximumFractionDigits: 1 }).format(size)} ${units[unit]}`;
}

function positiveId(value: unknown): number | null {
	return typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : null;
}

/** Maps an upload failure to a localized error kind; `stop` halts the rest of the queue. */
export function classifyUploadError(error: unknown): { kind: UploadErrorKind; duplicateOf: number | null; stop: boolean } {
	if (error instanceof ApiError) {
		if (error.problem?.code === 'upload_limit_exceeded' && error.status === 429) {
			return { kind: 'limit', duplicateOf: null, stop: false };
		}
		if (error.problem?.code === 'quota_exceeded' && (error.status === 409 || error.status === 413)) {
			return { kind: 'quota', duplicateOf: null, stop: false };
		}
		// Maintenance-mode 503s hit every queued file, so stop instead of hammering the server.
		if (error.problem?.maintenance === true) {
			return { kind: 'maintenance', duplicateOf: null, stop: true };
		}
		switch (error.status) {
			case 409: {
				const book = positiveId(error.problem?.duplicate_of_book_id);
				if (book !== null) return { kind: 'duplicate_book', duplicateOf: book, stop: false };
				const item = positiveId(error.problem?.duplicate_of_item_id);
				if (item !== null) return { kind: 'duplicate_item', duplicateOf: item, stop: false };
				return { kind: 'duplicate', duplicateOf: null, stop: false };
			}
			case 413:
				return { kind: 'too_large', duplicateOf: null, stop: false };
			case 415:
				return { kind: 'unsupported', duplicateOf: null, stop: false };
			case 400:
				return { kind: 'invalid', duplicateOf: null, stop: false };
			case 401:
				return { kind: 'unauthorized', duplicateOf: null, stop: true };
			case 403:
				return { kind: 'forbidden', duplicateOf: null, stop: true };
		}
		return { kind: error.status >= 500 ? 'server' : 'unknown', duplicateOf: null, stop: false };
	}
	return { kind: error instanceof TypeError ? 'network' : 'unknown', duplicateOf: null, stop: false };
}

export function isDuplicateError(kind: UploadErrorKind | null): boolean {
	return kind === 'duplicate_book' || kind === 'duplicate_item' || kind === 'duplicate';
}

/** Errors that may succeed on a later attempt without changing the file. */
export function isRetryableError(kind: UploadErrorKind | null): boolean {
	return kind === 'network' || kind === 'server' || kind === 'unknown' || kind === 'unauthorized' || kind === 'forbidden';
}

function isAbortError(error: unknown): boolean {
	return typeof error === 'object' && error !== null && (error as { name?: unknown }).name === 'AbortError';
}

interface DropItem {
	readonly kind: string;
	getAsFile(): File | null;
	webkitGetAsEntry?: () => { readonly isFile: boolean } | null;
}

/**
 * Reads files from a drop. Directories are ignored; string items (links, text) are ignored and
 * reported only when the drop carries no file items, because file managers often add them.
 */
export function filesFromDataTransfer(transfer: {
	readonly items?: ArrayLike<DropItem> | null;
	readonly files?: ArrayLike<File> | null;
} | null): { files: File[]; ignored: number } {
	if (!transfer) return { files: [], ignored: 0 };
	const items = transfer.items ? Array.from(transfer.items) : [];
	if (items.length === 0) return { files: Array.from(transfer.files ?? []), ignored: 0 };
	const files: File[] = [];
	let ignored = 0;
	let strings = 0;
	let fileItems = 0;
	for (const item of items) {
		if (item.kind !== 'file') {
			strings += 1;
			continue;
		}
		fileItems += 1;
		const entry = item.webkitGetAsEntry?.();
		const file = entry && !entry.isFile ? null : item.getAsFile();
		if (file) files.push(file);
		else ignored += 1;
	}
	return { files, ignored: fileItems === 0 ? ignored + strings : ignored };
}

interface Run {
	readonly controller: AbortController;
	readonly done: Promise<void>;
	readonly finish: () => void;
	halted: boolean;
	changed: boolean;
}

/**
 * Upload list and queue for the Bookheap dialog. Files are deduplicated by name, size and
 * modification time, uploaded `concurrency` at a time, and files added during a run join it.
 */
export class UploadQueue {
	rows = $state<UploadRow[]>([]);
	running = $state(false);
	notice = $state<UploadNotice | null>(null);
	/** Set when a 401/403/maintenance response halted the last run; pending rows are kept. */
	stopped = $state<'unauthorized' | 'forbidden' | 'maintenance' | null>(null);

	readonly #upload: Uploader;
	readonly #notify: () => void;
	readonly #concurrency: number;
	readonly #maxBytes: number;
	#nextId = 1;
	#active = 0;
	#run: Run | null = null;

	constructor({ upload, notify = notifyUploadChanged, concurrency = UPLOAD_CONCURRENCY, maxBytes = MAX_UPLOAD_BYTES }: UploadQueueOptions) {
		this.#upload = upload;
		this.#notify = () => notify();
		this.#concurrency = Math.max(1, concurrency);
		this.#maxBytes = maxBytes;
	}

	get maxBytes(): number {
		return this.#maxBytes;
	}

	get totalBytes(): number {
		return this.rows.reduce((sum, row) => sum + row.file.size, 0);
	}

	/** Uploaded private files that stayed in the heap because their import was not queued. */
	get unimported(): number {
		return this.rows.filter((row) => row.status === 'done' && row.importError !== null).length;
	}

	get counts(): { pending: number; uploading: number; uploaded: number; duplicates: number; failed: number; decisions: number; retryable: number } {
		const counts = { pending: 0, uploading: 0, uploaded: 0, duplicates: 0, failed: 0, decisions: 0, retryable: 0 };
		for (const row of this.rows) {
			if (row.status === 'pending') counts.pending += 1;
			else if (row.status === 'uploading') counts.uploading += 1;
			else if (row.status === 'done' && row.outcome === 'decision') counts.decisions += 1;
			else if (row.status === 'done') counts.uploaded += 1;
			else if (isDuplicateError(row.error)) counts.duplicates += 1;
			else {
				counts.failed += 1;
				if (isRetryableError(row.error)) counts.retryable += 1;
			}
		}
		return counts;
	}

	/** Appends new files; only exact re-adds are dropped, the server decides support and duplicates. */
	add(files: Iterable<File>, ignored = 0): AddResult {
		const known = new Set(this.rows.map((row) => row.key));
		let added = 0;
		let duplicates = 0;
		for (const file of files) {
			const key = fileKey(file);
			if (known.has(key)) {
				duplicates += 1;
				continue;
			}
			known.add(key);
			this.rows.push({
				id: this.#nextId++,
				key,
				file,
				status: 'pending',
				loaded: 0,
				total: file.size,
				error: null,
				duplicateOf: null,
				importError: null,
				outcome: null,
				jobID: null,
				decision: null,
				contentNotice: null,
				busy: false,
				limit: null
			});
			added += 1;
		}
		if (ignored > 0) this.notice = { unsupported: [], tooLarge: [], ignored };
		if (added > 0 && this.#run) this.#advance(this.#run);
		return { added, duplicates, unsupported: [], tooLarge: [] };
	}

	/** Removes one row unless it is uploading. */
	remove(id: number): boolean {
		const index = this.rows.findIndex((row) => row.id === id);
		if (index === -1 || this.rows[index].status === 'uploading') return false;
		this.rows.splice(index, 1);
		return true;
	}

	/** Removes every row; ignored while uploading. */
	clear(): boolean {
		if (this.running) return false;
		this.rows = [];
		this.stopped = null;
		return true;
	}

	/** Drops successfully uploaded rows, keeping pending, failed and undecided rows for later. */
	dropDone(): void {
		if (this.rows.some((row) => row.status === 'done' && row.outcome !== 'decision')) {
			this.rows = this.rows.filter((row) => row.status !== 'done' || row.outcome === 'decision');
		}
	}

	dismissNotice(): void {
		this.notice = null;
	}

	/** Uploads every pending row; resolves when the run ends. Files added meanwhile join the run. */
	start(): Promise<void> {
		const current = this.#run;
		if (current) {
			this.#advance(current);
			return current.done;
		}
		const { promise: done, resolve: finish } = Promise.withResolvers<void>();
		const run: Run = { controller: new AbortController(), done, finish, halted: false, changed: false };
		this.#run = run;
		this.running = true;
		this.stopped = null;
		this.#advance(run);
		return done;
	}

	/** Re-queues retryable failures and starts uploading them. */
	retryFailed(): Promise<void> {
		for (const row of this.rows) {
			if (row.status === 'error' && isRetryableError(row.error)) this.#reset(row);
		}
		return this.start();
	}

	/**
	 * Applies the reader's choice to a paused upload. A failed request keeps the row
	 * and its decision so the buttons stay available for another attempt.
	 */
	async decide(rowID: number, action: 'attach' | 'new' | 'discard', attachBookID?: number): Promise<void> {
		const target = this.#decidable(rowID);
		if (!target) return;
		const { row, decision } = target;
		row.busy = true;
		row.status = 'done';
		row.error = null;
		try {
			if (action === 'discard') {
				await decideUpload(decision.item_id, action);
				this.rows = this.rows.filter((candidate) => candidate.id !== rowID);
				this.#notify();
				pushToast({ kind: 'success', message: m['upload.decision.discarded']() });
				return;
			}
			const { import_job_id } = await decideUpload(decision.item_id, action, attachBookID);
			row.outcome = 'queued';
			row.decision = null;
			row.jobID = import_job_id;
			this.#notify();
		} catch {
			row.status = 'error';
			row.error = 'decision_failed';
		} finally {
			row.busy = false;
		}
	}

	/** Restores the removed book a paused upload matches. */
	async restore(rowID: number): Promise<void> {
		const target = this.#decidable(rowID);
		if (!target) return;
		const { row, decision } = target;
		row.busy = true;
		row.status = 'done';
		row.error = null;
		try {
			await restoreUpload(decision.item_id);
			row.outcome = 'queued';
			row.decision = null;
			row.jobID = null;
			pushToast({ kind: 'success', message: m['upload.decision.restored']() });
			this.#notify();
		} catch {
			row.status = 'error';
			row.error = 'decision_failed';
		} finally {
			row.busy = false;
		}
	}

	/** The row a decision may act on; null when it is missing, busy or already resolved. */
	#decidable(rowID: number): { row: UploadRow; decision: UploadDecision } | null {
		const row = this.rows.find((candidate) => candidate.id === rowID);
		if (!row || row.busy || row.outcome !== 'decision' || row.decision === null) return null;
		return { row, decision: row.decision };
	}

	/** Aborts in-flight uploads and leaves unstarted rows pending; resolves when the run has ended. */
	abort(): Promise<void> {
		const run = this.#run;
		if (!run) return Promise.resolve();
		run.halted = true;
		run.controller.abort();
		return run.done;
	}

	#reset(row: UploadRow): void {
		row.status = 'pending';
		row.loaded = 0;
		row.total = row.file.size;
		row.error = null;
		row.duplicateOf = null;
		row.importError = null;
		row.outcome = null;
		row.jobID = null;
		row.decision = null;
		row.contentNotice = null;
		row.busy = false;
		row.limit = null;
	}

	/** Fills available upload slots, ending the run when nothing is left in flight. */
	#advance(run: Run): void {
		if (this.#run !== run) return;
		if (run.halted) {
			if (this.#active === 0) this.#finish(run);
			return;
		}
		this.#pump(run);
	}

	#pump(run: Run): void {
		if (this.#run !== run || run.halted) return;
		while (!run.halted && this.#active < this.#concurrency) {
			const row = this.rows.find((candidate) => candidate.status === 'pending');
			if (!row) break;
			this.#active += 1;
			void this.#send(run, row);
		}
		if (!run.halted && this.#active === 0) this.#finish(run);
	}

	async #send(run: Run, row: UploadRow): Promise<void> {
		row.status = 'uploading';
		row.loaded = 0;
		row.error = null;
		row.limit = null;
		try {
			const uploaded = await this.#upload(row.file, {
				signal: run.controller.signal,
				onprogress: (loaded, total) => {
					row.total = total ?? row.file.size;
					row.loaded = Math.min(loaded, row.total);
				}
			});
			run.changed = true;
			row.status = 'done';
			row.loaded = row.total;
			row.importError = uploaded.assignment_error ?? null;
			row.contentNotice = uploaded.notice ?? null;
			if (uploaded.decision) {
				row.outcome = 'decision';
				row.decision = uploaded.decision;
				row.jobID = null;
			} else {
				row.outcome = uploaded.pending_review ? 'pending_review' : 'queued';
				row.jobID = typeof uploaded.import_job_id === 'number' ? uploaded.import_job_id : null;
			}
		} catch (error) {
			if (run.controller.signal.aborted && isAbortError(error)) {
				this.#reset(row);
			} else {
				const failure = classifyUploadError(error);
				row.status = 'error';
				row.error = failure.kind;
				row.duplicateOf = failure.duplicateOf;
				row.limit = failure.kind === 'limit' ? uploadLimitFromError(error) : null;
				if (failure.stop) {
					run.halted = true;
					this.stopped = failure.kind as 'unauthorized' | 'forbidden' | 'maintenance';
				}
			}
		} finally {
			this.#active -= 1;
			this.#advance(run);
		}
	}

	#finish(run: Run): void {
		if (this.#run !== run) return;
		this.#run = null;
		this.running = false;
		if (run.changed) this.#notify();
		run.finish();
	}
}

const libraryQueues = new Map<number, UploadQueue>();

export function libraryUploadQueue(libraryID: number): UploadQueue {
	let queue = libraryQueues.get(libraryID);
	if (!queue) {
		queue = new UploadQueue({
			upload: (file, options) => uploadToLibrary(libraryID, file, options),
			notify: notifyUploadChanged
		});
		libraryQueues.set(libraryID, queue);
	}
	return queue;
}

export function uploadPercent(row: Pick<UploadRow, 'loaded' | 'total'>): number {
	if (row.total <= 0) return 0;
	return Math.max(0, Math.min(100, Math.round((row.loaded / row.total) * 100)));
}
