import { dayNumber } from './api.js';
import type { RecentBook } from './recent-activity-types.js';

export type RecentSort = 'recent' | 'time' | 'progress';

export type RelativeRead =
	| { kind: 'today' }
	| { kind: 'yesterday' }
	| { kind: 'days'; days: number }
	| { kind: 'date'; date: string };

/** Percent change versus the previous equal-length period; null when there is no baseline. */
export function deltaPercent(current: number, previous: number): number | null {
	if (!Number.isFinite(current) || !Number.isFinite(previous) || previous === 0) return null;
	return Math.round((100 * (current - previous) / previous) * 10) / 10;
}

/** Formats a comparison with an explicit direction. The sign is always shown for known deltas. */
export function formatDeltaPercent(delta: number | null): string {
	if (delta === null || !Number.isFinite(delta)) return '';
	const rounded = Math.round(delta);
	if (rounded === 0) return '±0%';
	return `${rounded > 0 ? '↑' : '↓'} ${Math.abs(rounded)}%`;
}

/** Calendar-date arithmetic only, so DST transitions cannot shift relative labels. */
export function relativeLastRead(lastRead: string, today: string): RelativeRead {
	const last = dayNumber(lastRead);
	const current = dayNumber(today);
	if (last === null || current === null) return { kind: 'date', date: lastRead };
	const difference = current - last;
	if (difference <= 0) return { kind: 'today' };
	if (difference === 1) return { kind: 'yesterday' };
	return { kind: 'days', days: difference };
}

export function progressGain(book: Pick<RecentBook, 'progress_start' | 'progress_end'>): number | null {
	if (book.progress_start === null || book.progress_end === null) return null;
	return book.progress_end - book.progress_start;
}

/** Stable client-side ordering; ties always fall back to the book id. */
export function sortRecentBooks(books: readonly RecentBook[], mode: RecentSort): RecentBook[] {
	return [...books].sort((a, b) => {
		if (mode === 'time' && a.active_seconds !== b.active_seconds) return b.active_seconds - a.active_seconds;
		if (mode === 'progress') {
			const gainA = progressGain(a);
			const gainB = progressGain(b);
			if (gainA !== gainB) {
				if (gainA === null) return 1;
				if (gainB === null) return -1;
				return gainB - gainA;
			}
		}
		if (mode === 'recent' && a.last_session_at !== b.last_session_at) return b.last_session_at - a.last_session_at;
		return a.book_id - b.book_id;
	});
}

/** Share of the largest book in the current table; avoids dividing by zero. */
export function sharePercent(seconds: number, maximum: number): number {
	if (!Number.isFinite(seconds) || !Number.isFinite(maximum) || seconds <= 0 || maximum <= 0) return 0;
	return Math.max(0, Math.min(100, (seconds / maximum) * 100));
}
