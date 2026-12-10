import type { JsonValue } from '#lib/api/client.js';
import {
	autoStatus, availableReadStatuses, statusPatch, storedPercentage, TERMINAL_STATUSES, userBookFromState
} from '#lib/bookview/user-book.js';
import { isHighlightStyle } from '#lib/reader/annotations.js';
import { normalizeHighlight, type Bookmark, type BookState, type Highlight, type Progress, type Setting } from '#lib/reader/types.js';
import { OfflineStorageError, outbox, rows } from './db.js';
import type { OutboxEntry, StoredRow, SyncMutation, UserBookRow } from './types.js';

function number(data: SyncMutation['data'], key: string): number {
	const value = data[key];
	if (typeof value !== 'number' || !Number.isFinite(value)) throw new OfflineStorageError(`Invalid queued ${key}.`);
	return value;
}

function text(data: SyncMutation['data'], key: string): string {
	const value = data[key];
	if (typeof value !== 'string') throw new OfflineStorageError(`Invalid queued ${key}.`);
	return value;
}

function nullableText(data: SyncMutation['data'], key: string): string | null {
	const value = data[key];
	if (value === null || typeof value === 'string') return value;
	throw new OfflineStorageError(`Invalid queued ${key}.`);
}

/** Optional field: queued mutations from a client that predates comments carry no body. */
function optionalText(data: SyncMutation['data'], key: string): string | null {
	const value = data[key];
	if (value === undefined || value === null) return null;
	if (typeof value === 'string') return value;
	throw new OfflineStorageError(`Invalid queued ${key}.`);
}

function nullableNumber(data: SyncMutation['data'], key: string): number | null {
	const value = data[key];
	if (value === null || (typeof value === 'number' && Number.isFinite(value))) return value;
	throw new OfflineStorageError(`Invalid queued ${key}.`);
}

function json(data: SyncMutation['data'], key: string): JsonValue {
	if (!(key in data)) throw new OfflineStorageError(`Invalid queued ${key}.`);
	return data[key];
}

function canonicalJson(value: JsonValue): string {
	if (Array.isArray(value)) return `[${value.map(canonicalJson).join(',')}]`;
	if (value !== null && typeof value === 'object') {
		return `{${Object.keys(value).sort().map((key) => `${JSON.stringify(key)}:${canonicalJson(value[key])}`).join(',')}}`;
	}
	return JSON.stringify(value);
}

export function replayMutations(
	bookId: number,
	base: BookState,
	baseSettings: Setting[],
	entries: OutboxEntry[]
): { state: BookState; settings: Setting[] } {
	let userBook = base.user_book;
	let progress = base.progress;
	// Cached snapshots written before comments merged into highlights lack `body_md`.
	const highlights = new Map(base.highlights.map((item) => {
		const row = normalizeHighlight(item);
		return [row.id, row] as const;
	}));
	const bookmarks = new Map((base.bookmarks ?? []).map((item) => [item.id, item]));
	const settings = new Map(baseSettings.map((item) => [item.key, item]));

	for (const { mutation, status } of entries) {
		if (status === 'stale' || status === 'rejected') continue;
		const { entity, op, data } = mutation;
		const updatedAt = new Date(mutation.updated_at).toISOString();
		if (entity === 'reading_progress' && op === 'upsert' && data.book_id === bookId) {
			if (progress && mutation.updated_at <= Date.parse(progress.updated_at)) continue;
			const previous = progress;
			const current = userBookFromState(userBook);
			progress = {
				book_file_id: nullableNumber(data, 'book_file_id'),
				source: text(data, 'source'),
				locator: json(data, 'locator'),
				percentage: storedPercentage(current?.status, number(data, 'percentage')),
				device: text(data, 'device'),
				device_id: text(data, 'device_id'),
				updated_at: updatedAt,
				rev: progress?.rev ?? 0
			};
			const next = autoStatus(current?.status ?? null, progress.percentage, {
				moved: progress.percentage !== (previous?.percentage ?? 0) ||
					canonicalJson(progress.locator) !== canonicalJson(previous?.locator ?? null),
				resumeStatus: current?.resume_status,
				readingCycle: current?.reading_cycle
			});
			if (next !== null && (!current || mutation.updated_at > Date.parse(current.updated_at))) {
				if (next === 'finished') progress = { ...progress, percentage: 1 };
				userBook = {
					...current,
					status: next,
					rating: current?.rating ?? null,
					started_at: current?.started_at ?? updatedAt,
					finished_at: next === 'finished' ? updatedAt : current?.finished_at ?? null,
					updated_at: updatedAt,
					rev: current?.rev ?? 0
				};
			}
		} else if (entity === 'user_books' && op === 'upsert' && data.book_id === bookId) {
			const current = userBookFromState(userBook);
			if (current && mutation.updated_at <= Date.parse(current.updated_at)) continue;
			let next;
			try {
				next = userBookFromState({ ...data, updated_at: updatedAt, rev: current?.rev ?? 0 });
			} catch {
				throw new OfflineStorageError('Invalid queued user book.');
			}
			if (!next || !availableReadStatuses(current, progress?.percentage ?? 0).includes(next.status)) {
				throw new OfflineStorageError('Invalid queued reading status transition.');
			}
			const dates = statusPatch(current, next.status, new Date(mutation.updated_at));
			if (dates.started_at !== undefined &&
				(next.started_at === null || (next.status === 'rereading' && TERMINAL_STATUSES.includes(current?.status ?? 'unread')))) {
				next.started_at = dates.started_at;
			}
			if (dates.finished_at !== undefined) next.finished_at = dates.finished_at;
			if (TERMINAL_STATUSES.includes(current?.status ?? 'unread') && TERMINAL_STATUSES.includes(next.status) && current?.finished_at) {
				next.finished_at = current.finished_at;
			}
			const restarting = next.status === 'rereading' && TERMINAL_STATUSES.includes(current?.status ?? 'unread');
			const completing = (next.status === 'finished' || next.status === 'skimmed') &&
				(next.status !== current?.status || progress === null);
			if (restarting || completing) {
				const percentage = restarting ? 0 : 1;
				const progressUpdatedAt = new Date(Math.max(mutation.updated_at, progress ? Date.parse(progress.updated_at) + 1 : 0)).toISOString();
				progress = progress
					? { ...progress, percentage, ...(restarting ? { locator: null } : {}), updated_at: progressUpdatedAt }
					: {
						book_file_id: null, source: 'web', percentage, locator: null,
						device: '', device_id: '', updated_at: progressUpdatedAt, rev: 0
					};
			}
			userBook = {
				...next,
				...(next.status === 'rereading' && TERMINAL_STATUSES.includes(current?.status ?? 'unread')
					? { reading_cycle: (current?.reading_cycle ?? 1) + 1 }
					: current?.reading_cycle !== undefined ? { reading_cycle: current.reading_cycle } : {}),
				...(next.status === 'on_hold'
					? { resume_status: current?.status === 'rereading' ? 'rereading' : current?.resume_status ?? 'reading' }
					: {})
			};
		} else if (entity === 'user_settings' && 'key' in mutation && op === 'upsert') {
			const previous = settings.get(mutation.key);
			settings.set(mutation.key, {
				key: mutation.key, value: json(data, 'value'), updated_at: updatedAt, rev: previous?.rev ?? 0
			});
		} else if (entity === 'highlights' && 'id' in mutation) {
			if (op === 'delete') {
				highlights.delete(mutation.id);
			} else if (data.book_id === bookId) {
				const previous = highlights.get(mutation.id);
				const style = data.style === undefined ? (previous?.style ?? 'highlight') : data.style;
				if (!isHighlightStyle(style)) throw new OfflineStorageError('Invalid queued highlight style.');
				highlights.set(mutation.id, {
					id: mutation.id,
					book_id: bookId,
					book_file_id: nullableNumber(data, 'book_file_id'),
					locator: json(data, 'locator'),
					position: number(data, 'position'),
					text: text(data, 'text'),
					body_md: optionalText(data, 'body_md') ?? previous?.body_md ?? '',
					// Presence-based: a queued write from a client that predates images must keep the stored hash.
					asset_sha256: Object.hasOwn(data, 'asset_sha256')
						? optionalText(data, 'asset_sha256') || null
						: previous?.asset_sha256 ?? null,
					color: text(data, 'color'),
					style,
					chapter: nullableText(data, 'chapter'),
					created_at: previous?.created_at ?? updatedAt,
					updated_at: updatedAt,
					deleted_at: null,
					rev: previous?.rev ?? 0
				});
			}
		} else if (entity === 'bookmarks' && 'id' in mutation) {
			if (op === 'delete') {
				bookmarks.delete(mutation.id);
			} else if (data.book_id === bookId) {
				const previous = bookmarks.get(mutation.id);
				bookmarks.set(mutation.id, {
					id: mutation.id,
					book_id: bookId,
					book_file_id: nullableNumber(data, 'book_file_id'),
					locator: json(data, 'locator'),
					position: number(data, 'position'),
					label: text(data, 'label'),
					chapter: nullableText(data, 'chapter'),
					created_at: previous?.created_at ?? updatedAt,
					updated_at: updatedAt,
					deleted_at: null,
					rev: previous?.rev ?? 0
				});
			}
		}
	}
	return {
		state: {
			user_book: userBook, progress, highlights: [...highlights.values()], bookmarks: [...bookmarks.values()]
		},
		settings: [...settings.values()]
	};
}

function snapshot(bookId: number, saved: StoredRow[]): { state: BookState; settings: Setting[] } {
	let userBook: UserBookRow | null = null;
	let progress: Progress | null = null;
	const highlights: Highlight[] = [];
	const bookmarks: Bookmark[] = [];
	const settings: Setting[] = [];
	for (const row of saved) {
		switch (row.entity) {
			case 'user_books':
				if (row.value.book_id === bookId) userBook = row.value;
				break;
			case 'reading_progress':
				if (row.value.book_id === bookId) progress = row.value;
				break;
			case 'highlights':
				if (row.value.book_id === bookId && !row.value.deleted_at) highlights.push(row.value);
				break;
			case 'bookmarks':
				if (row.value.book_id === bookId && !row.value.deleted_at) bookmarks.push(row.value);
				break;
			case 'user_settings':
				settings.push(row.value);
				break;
		}
	}
	return { state: { user_book: userBook, progress, highlights, bookmarks }, settings };
}

export async function readerState(
	account: number,
	bookId: number,
	online?: { state: BookState; settings: Setting[] }
): Promise<{ state: BookState; settings: Setting[] }> {
	const [saved, queued] = await Promise.all([rows(account), outbox(account)]);
	const base = online ?? snapshot(bookId, saved);
	return replayMutations(bookId, base.state, base.settings, queued);
}
