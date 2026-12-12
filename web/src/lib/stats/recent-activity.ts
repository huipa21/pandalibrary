import { dayNumber, formatHours } from './api.js';
import type { RecentDaily, RecentDailyBook } from './recent-activity-types.js';

export type RelativeRead =
	| { kind: 'today' }
	| { kind: 'yesterday' }
	| { kind: 'days'; days: number }
	| { kind: 'date'; date: string };

/** Percent change versus the previous calendar span (month or year); null without a baseline. */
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

/** Signed decimal-hour change; no baseline returns null rather than a fabricated zero. */
export function formatTimeDelta(current: number, previous: number | null): string | null {
	if (previous === null || !Number.isFinite(current) || !Number.isFinite(previous)) return null;
	const sign = current > previous ? '+' : current < previous ? '−' : '±';
	return `${sign}${formatHours(Math.abs(current - previous))}`;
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

export interface TimelineBucket {
	key: string;
	label: string;
	start: string;
	end: string;
	active_seconds: number;
	books: RecentDailyBook[];
}

export type TimelineMode = 'day' | 'month';

/**
 * Buckets the daily series for the timeline chart: `day` keeps one bucket per calendar day,
 * `month` rolls the series into calendar months keyed `YYYY-MM`.
 * Buckets are clipped to the supplied daily series; every bucket is non-null.
 */
export function timelineBuckets(daily: readonly RecentDaily[], mode: TimelineMode): TimelineBucket[] {
	const buckets = new Map<string, TimelineBucket>();
	for (const day of daily) {
		const key = mode === 'month' ? day.date.slice(0, 7) : day.date;
		let bucket = buckets.get(key);
		if (!bucket) {
			bucket = { key, label: key, start: day.date, end: day.date, active_seconds: 0, books: [] };
			buckets.set(key, bucket);
		}
		bucket.end = day.date;
		bucket.active_seconds += day.active_seconds;
		for (const entry of day.books) {
			let book = bucket.books.find((item) => item.book_id === entry.book_id);
			if (!book) {
				book = { book_id: entry.book_id, active_seconds: 0 };
				bucket.books.push(book);
			}
			book.active_seconds += entry.active_seconds;
		}
	}
	return [...buckets.values()].map((bucket) => ({
		...bucket,
		books: bucket.books
			.filter((book) => book.active_seconds > 0)
			.sort((a, b) => b.active_seconds - a.active_seconds || a.book_id - b.book_id)
	}));
}

/** Converts ordered entries to percentage segments with a cumulative start offset. */
export function stackSegments(entries: readonly RecentDailyBook[]): Array<RecentDailyBook & { start: number; percent: number }> {
	const positive = entries.filter((entry) => Number.isFinite(entry.active_seconds) && entry.active_seconds > 0);
	const total = positive.reduce((sum, entry) => sum + entry.active_seconds, 0);
	if (total <= 0) return [];
	let start = 0;
	return positive.map((entry) => {
		const percent = (entry.active_seconds / total) * 100;
		const segment = { ...entry, start, percent };
		start += percent;
		return segment;
	});
}
