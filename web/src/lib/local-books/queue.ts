import type { JsonValue } from '#lib/api/client.js';
import type { Mutation } from '#lib/reader/api.js';
import { postLocalProgress, type LocalProgressPayload } from './api.js';
import { QUEUE_STORE, openLocalBooksDatabase, requestResult, transactionDone } from './idb.js';

export type LocalQueueOperation = 'progress' | 'highlight' | 'annotation';

export interface LocalQueuedWrite {
	readonly id?: number;
	readonly op: LocalQueueOperation;
	readonly payload: JsonValue;
	readonly created_at: number;
}

export type LocalQueueSender = (write: LocalQueuedWrite) => Promise<void>;

let flushing: Promise<number> | null = null;
let listenersInstalled = false;

function online(): boolean {
	return typeof navigator === 'undefined' || navigator.onLine;
}

export async function enqueueLocalWrite(op: LocalQueueOperation, payload: JsonValue): Promise<void> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(QUEUE_STORE, 'readwrite');
	const done = transactionDone(transaction);
	transaction.objectStore(QUEUE_STORE).add({ op, payload, created_at: Date.now() });
	await done;
}

export async function listLocalQueue(): Promise<LocalQueuedWrite[]> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(QUEUE_STORE, 'readonly');
	const all = await requestResult(transaction.objectStore(QUEUE_STORE).getAll() as IDBRequest<LocalQueuedWrite[]>);
	return all.sort((a, b) => (a.id ?? 0) - (b.id ?? 0));
}

export async function removeLocalQueueEntry(id: number): Promise<void> {
	const database = await openLocalBooksDatabase();
	const transaction = database.transaction(QUEUE_STORE, 'readwrite');
	const done = transactionDone(transaction);
	transaction.objectStore(QUEUE_STORE).delete(id);
	await done;
}

async function defaultSender(write: LocalQueuedWrite): Promise<void> {
	if (write.op !== 'progress') {
		throw new Error(`The local queue cannot send ${write.op} operations yet.`);
	}
	await postLocalProgress(write.payload as unknown as LocalProgressPayload);
}

/**
 * Sends queued writes in creation order. Successful entries are removed; the first
 * failure leaves it and every later write in place so the next online event retries.
 */
export function flushLocalQueue(send: LocalQueueSender = defaultSender): Promise<number> {
	if (flushing) return flushing;
	flushing = (async () => {
		if (!online()) return 0;
		let sent = 0;
		for (const write of await listLocalQueue()) {
			try {
				await send(write);
			} catch (error) {
				console.error('Could not flush a local reading write', error);
				break;
			}
			if (write.id !== undefined) await removeLocalQueueEntry(write.id);
			sent += 1;
		}
		return sent;
	})().finally(() => {
		flushing = null;
	});
	return flushing;
}

/** Flushes on reconnect and when the tab becomes visible again. */
export function registerLocalQueueFlush(): () => void {
	if (listenersInstalled || typeof window === 'undefined') return () => {};
	listenersInstalled = true;
	const flush = () => { void flushLocalQueue().catch(() => {}); };
	window.addEventListener('online', flush);
	document.addEventListener('visibilitychange', flush);
	flush();
	return () => {
		listenersInstalled = false;
		window.removeEventListener('online', flush);
		document.removeEventListener('visibilitychange', flush);
	};
}

export function progressPayloadFromMutation(mutation: Mutation): LocalProgressPayload {
	const data = mutation.data;
	const bookId = data.book_id;
	const fileId = data.book_file_id;
	const percentage = data.percentage;
	const locator = data.locator;
	const device = data.device;
	const deviceId = data.device_id;
	if (mutation.entity !== 'reading_progress' || mutation.op !== 'upsert' ||
		typeof bookId !== 'number' || !Number.isSafeInteger(bookId) || bookId < 1 ||
		(fileId !== undefined && (typeof fileId !== 'number' || !Number.isSafeInteger(fileId) || fileId < 1)) ||
		typeof percentage !== 'number' || !Number.isFinite(percentage) ||
		typeof device !== 'string' || typeof deviceId !== 'string' ||
		(locator !== null && typeof locator !== 'object')) {
		throw new Error('The reading progress mutation is invalid.');
	}
	return {
		book_id: bookId,
		...(typeof fileId === 'number' ? { book_file_id: fileId } : {}),
		percentage: Math.min(1, Math.max(0, percentage)),
		locator: locator as JsonValue,
		device,
		device_id: deviceId,
		updated_at: mutation.updated_at,
		rev: 0
	};
}

/** Adapts the controller's periodic progress gate to the durable local queue. */
export class LocalProgressWriter {
	constructor(private readonly onError: (error: unknown) => void) {}

	schedule(mutation: Mutation): void {
		try {
			void enqueueLocalWrite('progress', progressPayloadFromMutation(mutation) as unknown as JsonValue)
				.then(() => flushLocalQueue())
				.catch(this.onError);
		} catch (error) {
			this.onError(error);
		}
	}

	async flush(): Promise<void> {
		await flushLocalQueue();
	}
}
