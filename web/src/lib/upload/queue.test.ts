import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '#lib/api/client.js';
import {
	MAX_UPLOAD_BYTES,
	UploadQueue,
	classifyUploadError,
	filesFromDataTransfer,
	formatBytes,
	isRetryableError,
	uploadPercent,
	type UploadQueueOptions,
	type UploadResult,
	type Uploader
} from './queue.svelte.js';

function file(name: string, size = 10, lastModified = 1): File {
	const result = new File([new Uint8Array(Math.min(size, 16))], name, { lastModified });
	if (size !== result.size) Object.defineProperty(result, 'size', { value: size });
	return result;
}

function accepted(jobID = 1): UploadResult {
	return { pending_review: false, import_job_id: jobID };
}

function problem(status: number, extra: Record<string, unknown> = {}): ApiError {
	const body = { title: 'error', status, ...extra };
	return new ApiError(status, statusText(status), JSON.stringify(body), body);
}

function statusText(status: number): string {
	return status === 429 ? 'Too Many Requests' : 'error';
}

interface Call {
	file: File;
	signal: AbortSignal;
	onprogress: (loaded: number, total: number | null) => void;
	resolve: (result: UploadResult) => void;
	reject: (error: unknown) => void;
}

/** Uploader whose requests stay in flight until the test settles them. */
function controlledUploader() {
	const calls: Call[] = [];
	const upload: Uploader = (file, { signal, onprogress }) =>
		new Promise<UploadResult>((resolve, reject) => {
			calls.push({ file, signal, onprogress, resolve, reject });
			signal.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')), { once: true });
		});
	return { calls, upload };
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

function createQueue(options: UploadQueueOptions): UploadQueue {
	return new UploadQueue(options);
}

describe('UploadQueue adding files', () => {
	it('deduplicates by name, size and modification time on reselect and drop', () => {
		const queue = createQueue({ upload: vi.fn() });
		const a = file('a.epub', 10, 1);
		expect(queue.add([a, file('b.pdf')])).toMatchObject({ added: 2, duplicates: 0 });
		expect(queue.add([file('a.epub', 10, 1), file('a.epub', 11, 1), file('a.epub', 10, 2), file('c.cbz')])).toMatchObject({ added: 3, duplicates: 1 });
		expect(queue.add([a, a])).toMatchObject({ added: 0, duplicates: 2 });
		expect(queue.rows.map((row) => row.file.name)).toEqual(['a.epub', 'b.pdf', 'a.epub', 'a.epub', 'c.cbz']);
		expect(queue.rows.every((row) => row.status === 'pending')).toBe(true);
	});

	it('flags server rejections while other files keep uploading', async () => {
		const upload = vi
			.fn<Uploader>()
			.mockResolvedValueOnce(accepted(1))
			.mockRejectedValueOnce(problem(415))
			.mockRejectedValueOnce(problem(413))
			.mockRejectedValueOnce(problem(409, { duplicate_of_item_id: 7 }))
			.mockResolvedValueOnce(accepted(2));
		const queue = createQueue({ upload, maxBytes: 100 });
		const result = queue.add([file('ok.AZW3'), file('bad.epub'), file('big.fb2'), file('dup.fb2'), file('ok.fbz')], 2);
		expect(result).toEqual({ added: 5, duplicates: 0, unsupported: [], tooLarge: [] });
		expect(queue.notice).toEqual({ unsupported: [], tooLarge: [], ignored: 2 });
		queue.dismissNotice();
		expect(queue.notice).toBeNull();
		await queue.start();
		expect(upload).toHaveBeenCalledTimes(5);
		expect(queue.rows.map((row) => [row.error, row.duplicateOf])).toEqual([
			[null, null],
			['unsupported', null],
			['too_large', null],
			['duplicate_item', 7],
			[null, null]
		]);
		expect(queue.counts).toMatchObject({ uploaded: 2, duplicates: 1, failed: 2 });
		expect(new UploadQueue({ upload: vi.fn() }).maxBytes).toBe(MAX_UPLOAD_BYTES);
	});

	it('removes one row and clears all, but not rows or lists that are uploading', async () => {
		const { calls, upload } = controlledUploader();
		const queue = createQueue({ upload, notify: vi.fn(), concurrency: 1 });
		queue.add([file('a.epub'), file('b.epub'), file('c.epub')]);
		const [, b] = queue.rows;
		expect(queue.remove(b.id)).toBe(true);
		expect(queue.rows.map((row) => row.file.name)).toEqual(['a.epub', 'c.epub']);
		expect(queue.totalBytes).toBe(20);

		const run = queue.start();
		expect(queue.rows[0].status).toBe('uploading');
		expect(queue.remove(queue.rows[0].id)).toBe(false);
		expect(queue.clear()).toBe(false);
		expect(queue.remove(queue.rows[1].id)).toBe(true);
		calls[0].resolve(accepted(1));
		await run;
		expect(queue.clear()).toBe(true);
		expect(queue.rows).toEqual([]);
		expect(queue.remove(999)).toBe(false);
	});
});

describe('UploadQueue uploading', () => {
	it('marks accepted uploads and records their outcome', async () => {
		const upload = vi
			.fn<Uploader>()
			.mockResolvedValueOnce({ pending_review: true, submission_id: 4 })
			.mockResolvedValueOnce(accepted(5));
		const notify = vi.fn();
		const queue = createQueue({ upload, notify });
		queue.add([file('pending.epub'), file('queued.epub')]);
		await queue.start();
		expect(queue.rows[0]).toMatchObject({ status: 'done', outcome: 'pending_review', jobID: null });
		expect(queue.rows[1]).toMatchObject({ status: 'done', outcome: 'queued', jobID: 5 });
		expect(notify).toHaveBeenCalledTimes(1);
	});

	it('re-queues retryable failures', async () => {
		const upload = vi.fn<Uploader>().mockRejectedValueOnce(new TypeError('offline')).mockResolvedValue(accepted(1));
		const notify = vi.fn();
		const queue = createQueue({ upload, notify });
		queue.add([file('a.epub')]);
		await queue.start();
		expect(queue.rows[0]).toMatchObject({ status: 'error', error: 'network' });
		await queue.retryFailed();
		expect(upload).toHaveBeenCalledTimes(2);
		expect(queue.rows[0]).toMatchObject({ status: 'done' });
		expect(notify).toHaveBeenCalledTimes(1);
	});

	it('uploads at most two files at a time and moves rows through every status', async () => {
		const { calls, upload } = controlledUploader();
		const notify = vi.fn();
		const queue = createQueue({ upload, notify });
		queue.add([file('a.epub'), file('b.epub'), file('c.epub'), file('d.epub')]);
		const run = queue.start();
		expect(queue.running).toBe(true);
		expect(calls.map((call) => call.file.name)).toEqual(['a.epub', 'b.epub']);
		expect(queue.rows.map((row) => row.status)).toEqual(['uploading', 'uploading', 'pending', 'pending']);

		calls[0].onprogress(25, 100);
		expect(queue.rows[0]).toMatchObject({ loaded: 25, total: 100 });
		expect(uploadPercent(queue.rows[0])).toBe(25);
		calls[0].onprogress(5, null);
		expect(queue.rows[0]).toMatchObject({ loaded: 5, total: 10 });
		expect(uploadPercent(queue.rows[0])).toBe(50);

		calls[0].resolve(accepted(1));
		await flush();
		expect(queue.rows[0]).toMatchObject({ status: 'done' });
		expect(uploadPercent(queue.rows[0])).toBe(100);
		expect(calls).toHaveLength(3);

		queue.add([file('late.epub')]);
		expect(calls).toHaveLength(3);
		calls[1].reject(new TypeError('Network request failed'));
		await flush();
		expect(calls.map((call) => call.file.name)).toEqual(['a.epub', 'b.epub', 'c.epub', 'd.epub']);
		calls[2].resolve(accepted(3));
		await flush();
		expect(calls.at(-1)?.file.name).toBe('late.epub');
		calls[3].resolve(accepted(4));
		calls[4].resolve(accepted(5));
		await run;

		expect(queue.running).toBe(false);
		expect(queue.rows.map((row) => row.status)).toEqual(['done', 'error', 'done', 'done', 'done']);
		expect(queue.counts).toMatchObject({ uploaded: 4, duplicates: 0, failed: 1, retryable: 1, pending: 0 });
		expect(notify).toHaveBeenCalledTimes(1);
	});

	it('adds files to a run when only one upload is left in flight', async () => {
		const { calls, upload } = controlledUploader();
		const queue = createQueue({ upload, notify: vi.fn() });
		queue.add([file('a.epub')]);
		const run = queue.start();
		queue.add([file('b.epub'), file('c.epub')]);
		expect(calls.map((call) => call.file.name)).toEqual(['a.epub', 'b.epub']);
		for (const call of calls) call.resolve(accepted(1));
		await flush();
		calls[2].resolve(accepted(3));
		await run;
		expect(queue.counts.uploaded).toBe(3);
	});

	it('maps duplicate, size, format, limit and server errors to localized kinds', async () => {
		const errors = [
			problem(409, { duplicate_of_book_id: 42 }),
			problem(409, { duplicate_of_item_id: 7 }),
			problem(413),
			problem(415),
			problem(429, { code: 'upload_limit_exceeded', scope: 'public', window: 'hour', limit: 5, used: 5, requested: 1, retry_after: 60 }),
			problem(503),
			new TypeError('offline')
		];
		const upload = vi.fn<Uploader>().mockImplementation(async () => {
			throw errors.shift();
		});
		const notify = vi.fn();
		const queue = createQueue({ upload, notify });
		queue.add(['a', 'b', 'c', 'd', 'e', 'f', 'g'].map((name) => file(`${name}.epub`)));
		await queue.start();
		expect(queue.rows.map((row) => [row.error, row.duplicateOf])).toEqual([
			['duplicate_book', 42], ['duplicate_item', 7], ['too_large', null], ['unsupported', null],
			['limit', null], ['server', null], ['network', null]
		]);
		expect(queue.rows[4].limit).toMatchObject({ scope: 'public', window: 'hour', limit: 5, used: 5, retry_after: 60 });
		expect(queue.counts).toMatchObject({ uploaded: 0, duplicates: 2, failed: 5, retryable: 2 });
		expect(notify).not.toHaveBeenCalled();
	});

	it('stops the queue on 401/403 and keeps the remaining rows pending', async () => {
		const upload = vi.fn<Uploader>().mockRejectedValueOnce(problem(401)).mockResolvedValue(accepted(2));
		const queue = createQueue({ upload, notify: vi.fn(), concurrency: 1 });
		queue.add([file('a.epub'), file('b.epub'), file('c.epub')]);
		await queue.start();
		expect(upload).toHaveBeenCalledTimes(1);
		expect(queue.stopped).toBe('unauthorized');
		expect(queue.rows.map((row) => row.status)).toEqual(['error', 'pending', 'pending']);
		expect(queue.rows[0].error).toBe('unauthorized');

		upload.mockRejectedValueOnce(problem(403));
		await queue.start();
		expect(queue.stopped).toBe('forbidden');
		expect(queue.rows.map((row) => row.status)).toEqual(['error', 'error', 'pending']);
	});

	it('retries only retryable failures and dispatches one change event per run', async () => {
		const upload = vi
			.fn<Uploader>()
			.mockRejectedValueOnce(problem(500))
			.mockRejectedValueOnce(problem(409, { duplicate_of_item_id: 3 }))
			.mockRejectedValueOnce(problem(415))
			.mockResolvedValueOnce(accepted(4))
			.mockResolvedValueOnce(accepted(1));
		const notify = vi.fn();
		const queue = createQueue({ upload, notify, concurrency: 1 });
		queue.add([file('a.epub'), file('b.epub'), file('c.epub'), file('d.epub')]);
		await queue.start();
		expect(notify).toHaveBeenCalledTimes(1);
		expect(queue.counts).toMatchObject({ uploaded: 1, retryable: 1 });

		await queue.retryFailed();
		expect(upload).toHaveBeenCalledTimes(5);
		expect(upload.mock.calls[4][0].name).toBe('a.epub');
		expect(queue.rows.map((row) => row.status)).toEqual(['done', 'error', 'error', 'done']);
		expect(queue.counts).toMatchObject({ uploaded: 2, duplicates: 1, failed: 1, retryable: 0 });
		expect(notify).toHaveBeenCalledTimes(2);

		await queue.retryFailed();
		expect(upload).toHaveBeenCalledTimes(5);
		expect(notify).toHaveBeenCalledTimes(2);
	});

	it('aborts in-flight uploads on a confirmed close and leaves unstarted rows unsent', async () => {
		const { calls, upload } = controlledUploader();
		const notify = vi.fn();
		const queue = createQueue({ upload, notify });
		queue.add([file('a.epub'), file('b.epub'), file('c.epub'), file('d.epub')]);
		const run = queue.start();
		calls[0].resolve(accepted(1));
		await flush();
		expect(calls).toHaveLength(3);
		calls[1].onprogress(5, 10);

		await queue.abort();
		await run;
		expect(calls).toHaveLength(3);
		expect(calls.slice(1).every((call) => call.signal.aborted)).toBe(true);
		expect(queue.running).toBe(false);
		expect(queue.rows.map((row) => row.status)).toEqual(['done', 'pending', 'pending', 'pending']);
		expect(queue.rows[1].loaded).toBe(0);
		expect(notify).toHaveBeenCalledTimes(1);

		queue.dropDone();
		expect(queue.rows.map((row) => row.file.name)).toEqual(['b.epub', 'c.epub', 'd.epub']);
		await expect(queue.abort()).resolves.toBeUndefined();
	});
});

describe('upload helpers', () => {
	it('classifies quota and limit problems separately from duplicates and size limits', () => {
		expect(classifyUploadError(problem(409, { code: 'quota_exceeded' }))).toEqual({ kind: 'quota', duplicateOf: null, stop: false });
		expect(classifyUploadError(problem(413, { code: 'quota_exceeded' })).kind).toBe('quota');
		expect(classifyUploadError(problem(429, { code: 'upload_limit_exceeded' })).kind).toBe('limit');
		expect(classifyUploadError(problem(409)).kind).toBe('duplicate');
		expect(classifyUploadError(problem(413)).kind).toBe('too_large');
		expect(isRetryableError('quota')).toBe(false);
		expect(isRetryableError('limit')).toBe(false);
	});

	it('classifies 409 without a reference and other statuses', () => {
		expect(classifyUploadError(problem(409))).toEqual({ kind: 'duplicate', duplicateOf: null, stop: false });
		expect(classifyUploadError(problem(409, { duplicate_of_book_id: 'x' })).kind).toBe('duplicate');
		expect(classifyUploadError(problem(400)).kind).toBe('invalid');
		expect(classifyUploadError(problem(403))).toMatchObject({ kind: 'forbidden', stop: true });
		expect(classifyUploadError(problem(503))).toEqual({ kind: 'server', duplicateOf: null, stop: false });
		expect(classifyUploadError(new Error('boom')).kind).toBe('unknown');
	});

	it('stops the queue when the site is in maintenance mode', () => {
		expect(classifyUploadError(problem(503, { maintenance: true, retry_after: 3, reason: 'restore' })))
			.toEqual({ kind: 'maintenance', duplicateOf: null, stop: true });
		expect(classifyUploadError(problem(503, { maintenance: false })).kind).toBe('server');
	});

	it('reads dropped files and ignores directories and non-file items', () => {
		const a = file('a.epub');
		const entry = (isFile: boolean) => () => ({ isFile });
		const items = [
			{ kind: 'file', getAsFile: () => a, webkitGetAsEntry: entry(true) },
			{ kind: 'file', getAsFile: () => file('folder'), webkitGetAsEntry: entry(false) },
			{ kind: 'string', getAsFile: () => null }
		];
		expect(filesFromDataTransfer({ items })).toEqual({ files: [a], ignored: 1 });
		expect(filesFromDataTransfer({ items: [{ kind: 'string', getAsFile: () => null }] })).toEqual({ files: [], ignored: 1 });
		expect(filesFromDataTransfer({ items: [], files: [a] })).toEqual({ files: [a], ignored: 0 });
		expect(filesFromDataTransfer(null)).toEqual({ files: [], ignored: 0 });
	});

	it('formats sizes', () => {
		expect(formatBytes(512, 'en')).toBe('512 B');
		expect(formatBytes(13_002_342, 'en')).toBe('12.4 MB');
		expect(formatBytes(MAX_UPLOAD_BYTES, 'en')).toBe('1 GB');
	});
});
