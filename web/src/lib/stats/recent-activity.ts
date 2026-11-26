import * as m from '#lib/paraglide/messages.js';
import { addDays, dayNumber, formatDuration } from './api.js';
import type {
	RecentBook, RecentBookProgress, RecentBookWeek, RecentCurrent, RecentDaily,
	RecentDailyBook, RecentMilestone, RecentRhythm
} from './recent-activity-types.js';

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

export function formatPercent(value: number): string {
	return `${Math.round(value * 100)}%`;
}

/** Raw progress cell: both endpoints, only the latest, or an explicit missing marker. */
export function formatProgress(book: Pick<RecentBook, 'progress_start' | 'progress_end'>): string {
	if (book.progress_start !== null && book.progress_end !== null) {
		return `${formatPercent(book.progress_start)} → ${formatPercent(book.progress_end)}`;
	}
	if (book.progress_end !== null) return formatPercent(book.progress_end);
	return '—';
}

/** Muted gain chip; regressions stay negative rather than being hidden. */
export function formatProgressGain(book: Pick<RecentBook, 'progress_start' | 'progress_end'>): string {
	const gain = progressGain(book);
	if (gain === null) return '';
	const points = Math.round(gain * 100);
	if (points === 0) return '';
	return `${points > 0 ? '+' : '−'}${Math.abs(points)}%`;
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

export interface TimelineBucket {
	key: string;
	label: string;
	start: string;
	end: string;
	active_seconds: number;
	books: RecentDailyBook[];
}

export interface StackSegment extends RecentDailyBook {
	start: number;
	percent: number;
}

function isoWeekStart(date: string): string {
	const days = dayNumber(date);
	if (days === null) throw new RangeError(`Invalid calendar date: ${date}`);
	const weekday = ((days + 4) % 7 + 7) % 7; // 1970-01-01 was Thursday; Monday = 0.
	return addDays(date, -((weekday + 6) % 7));
}

/**
 * Keeps daily bars for short ranges and rolls 90 days into ISO calendar weeks.
 * Weeks are clipped to the supplied daily series; every bucket is non-null.
 */
export function weeklyBuckets(daily: readonly RecentDaily[], days: number): TimelineBucket[] {
	const weekly = days === 90;
	const buckets = new Map<string, TimelineBucket>();
	for (const day of daily) {
		const key = weekly ? isoWeekStart(day.date) : day.date;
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
export function stackSegments(entries: readonly RecentDailyBook[]): StackSegment[] {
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

export type ActivityBucket = 'active' | 'slowing' | 'inactive';

/** Session recency in whole calendar days, independent of the selected period. */
export function activityBucket(lastRead: string | null, today: string): ActivityBucket {
	if (lastRead === null) return 'inactive';
	const last = dayNumber(lastRead);
	const current = dayNumber(today);
	if (last === null || current === null) return 'inactive';
	const days = current - last;
	if (days <= 7) return 'active';
	if (days <= 30) return 'slowing';
	return 'inactive';
}

/** Groups current-shelf books while preserving the server's recency order in each bucket. */
export function groupCurrentBooks(
	books: readonly RecentCurrent[], today: string
): Record<ActivityBucket, RecentCurrent[]> {
	const groups: Record<ActivityBucket, RecentCurrent[]> = { active: [], slowing: [], inactive: [] };
	for (const book of books) groups[activityBucket(book.last_read, today)].push(book);
	return groups;
}

export interface RhythmWeek {
	week_start: string;
	entries: RecentDailyBook[];
}

/** Complete ISO-week columns for the period, including weeks with no sessions. */
export function rhythmWeeks(
	weekly: RecentRhythm['weekly'], from: string, to: string
): RhythmWeek[] {
	const first = isoWeekStart(from);
	const last = isoWeekStart(to);
	const byWeek = new Map<string, RecentDailyBook[]>();
	for (const entry of weekly) {
		if (!Number.isFinite(entry.active_seconds) || entry.active_seconds <= 0) continue;
		const entries = byWeek.get(entry.week_start) ?? [];
		entries.push({ book_id: entry.book_id, active_seconds: entry.active_seconds });
		byWeek.set(entry.week_start, entries);
	}
	const result: RhythmWeek[] = [];
	for (let week = first; dayNumber(week) !== null && week <= last; week = addDays(week, 7)) {
		const entries = (byWeek.get(week) ?? []).sort((a, b) =>
			b.active_seconds - a.active_seconds || a.book_id - b.book_id);
		result.push({ week_start: week, entries });
	}
	return result;
}

/** Localized factual sentence for a milestone; callers render it as the book link. */
export function milestoneMessage(event: RecentMilestone): string {
	switch (event.kind) {
		case 'finished':
			return m['stats.recent.milestone.finished']({
				title: event.title, duration: formatDuration(event.active_seconds ?? 0), days: event.days ?? 0
			});
		case 'started':
			return m['stats.recent.milestone.started']({ title: event.title });
		case 'returned':
			return m['stats.recent.milestone.returned']({ title: event.title, days: event.gap_days ?? 0 });
		case 'progress':
			return m['stats.recent.milestone.progress']({
				title: event.title, percent: Math.round((event.percentage ?? 0) * 100)
			});
	}
}

export interface ProgressPoint {
	recorded_on: string;
	percentage: number;
	x: number;
	y: number;
}

/** Week-over-week active-time change with an explicit no-baseline null. */
export function weekDeltaPercent(weekly: readonly RecentBookWeek[]): number | null {
	if (weekly.length < 2) return null;
	return deltaPercent(
		weekly[weekly.length - 1].active_seconds,
		weekly[weekly.length - 2].active_seconds
	);
}

/** Maps progress samples onto the selected from→to x axis and a 0–100% inverted y axis. */
export function progressPoints(
	progress: readonly RecentBookProgress[], from: string, to: string, width: number, height: number
): ProgressPoint[] {
	const start = dayNumber(from);
	const end = dayNumber(to);
	if (start === null || end === null || end <= start) return [];
	return [...progress]
		.map((sample) => ({ sample, day: dayNumber(sample.recorded_on) }))
		.filter(({ sample, day }) =>
			day !== null && day >= start && day <= end &&
			Number.isFinite(sample.percentage) && sample.percentage >= 0 && sample.percentage <= 1)
		.sort((a, b) => (a.day ?? 0) - (b.day ?? 0))
		.map(({ sample, day }) => ({
			recorded_on: sample.recorded_on,
			percentage: sample.percentage,
			x: ((day! - start) / (end - start)) * width,
			y: (1 - sample.percentage) * height
		}));
}

/** Signed one-decimal percentage-points-per-hour value; null has no invented number. */
export function formatProgressPerHour(value: number | null): string {
	if (value === null || !Number.isFinite(value)) return '';
	const sign = value > 0 ? '+' : value < 0 ? '−' : '±';
	return `${sign}${Math.abs(value).toFixed(1)}`;
}
