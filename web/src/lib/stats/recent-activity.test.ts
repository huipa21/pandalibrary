import { describe, expect, it } from 'vitest';
import {
	deltaPercent, formatDeltaPercent, progressGain, formatProgress, formatProgressGain, relativeLastRead, sharePercent, sortRecentBooks,
	stackSegments, weeklyBuckets, activityBucket, groupCurrentBooks, rhythmWeeks, milestoneMessage,
	weekDeltaPercent, progressPoints, formatProgressPerHour
} from './recent-activity.js';
import type {
	RecentBook, RecentBookProgress, RecentBookWeek, RecentCurrent, RecentDaily, RecentMilestone
} from './recent-activity-types.js';

function book(id: number, overrides: Partial<RecentBook> = {}): RecentBook {
	return {
		book_id: id, title: `Book ${id}`, authors: [], cover_url: null,
		last_read: '2026-03-02', last_session_at: 1_000 - id, active_seconds: 60,
		session_count: 1, pages_turned: null, progress_start: null,
		progress_end: null, latest_percentage: null, ...overrides
	};
}

describe('recent comparison', () => {
	it('formats signed deltas and handles the no-baseline and flat cases', () => {
		expect(deltaPercent(5400, 1800)).toBe(200);
		expect(deltaPercent(1800, 5400)).toBe(-66.7);
		expect(deltaPercent(120, 0)).toBeNull();
		expect(formatDeltaPercent(18.4)).toBe('↑ 18%');
		expect(formatDeltaPercent(-18.6)).toBe('↓ 19%');
		expect(formatDeltaPercent(0)).toBe('±0%');
		expect(formatDeltaPercent(null)).toBe('');
	});

	it('derives progress gain honestly, including regressions and missing endpoints', () => {
		expect(progressGain(book(1, { progress_start: 0.34, progress_end: 0.51 }))).toBeCloseTo(0.17);
		expect(progressGain(book(1, { progress_start: 0.5, progress_end: 0.2 }))).toBeCloseTo(-0.3);
		expect(progressGain(book(1, { progress_start: null, progress_end: 0.5 }))).toBeNull();
	});

	it('formats both progress endpoints, only the latest, or a dash, with rounded gain chips', () => {
		expect(formatProgress(book(1, { progress_start: 0.343, progress_end: 0.506 }))).toBe('34% → 51%');
		expect(formatProgress(book(1, { progress_start: 0.34, progress_end: 0.51 }))).toBe('34% → 51%');
		expect(formatProgress(book(1, { progress_start: null, progress_end: 0.51 }))).toBe('51%');
		expect(formatProgress(book(1, { progress_start: 0.34, progress_end: null }))).toBe('—');
		expect(formatProgress(book(1))).toBe('—');
		expect(formatProgressGain(book(1, { progress_start: 0.34, progress_end: 0.51 }))).toBe('+17%');
		expect(formatProgressGain(book(1, { progress_start: 0.51, progress_end: 0.48 }))).toBe('−3%');
		expect(formatProgressGain(book(1, { progress_start: 0.5, progress_end: 0.5 }))).toBe('');
		expect(formatProgressGain(book(1, { progress_start: null, progress_end: 0.5 }))).toBe('');
	});
});

describe('recent sorting', () => {
	it('sorts recent, most time and most progress with book-id tie-breaks without mutating input', () => {
		const source = [
			book(3, { last_session_at: 30, active_seconds: 10, progress_start: 0.1, progress_end: 0.2 }),
			book(1, { last_session_at: 30, active_seconds: 20, progress_start: 0.1, progress_end: 0.4 }),
			book(2, { last_session_at: 50, active_seconds: 20, progress_start: null, progress_end: 0.9 })
		];
		expect(sortRecentBooks(source, 'recent').map((item) => item.book_id)).toEqual([2, 1, 3]);
		expect(sortRecentBooks(source, 'time').map((item) => item.book_id)).toEqual([1, 2, 3]);
		expect(sortRecentBooks(source, 'progress').map((item) => item.book_id)).toEqual([1, 3, 2]);
		expect(source.map((item) => item.book_id)).toEqual([3, 1, 2]);
	});
});

describe('recent labels and shares', () => {
	it('uses calendar-day differences across DST and falls back to ISO for invalid dates', () => {
		expect(relativeLastRead('2026-03-02', '2026-03-02')).toEqual({ kind: 'today' });
		expect(relativeLastRead('2026-03-01', '2026-03-02')).toEqual({ kind: 'yesterday' });
		expect(relativeLastRead('2026-02-20', '2026-03-02')).toEqual({ kind: 'days', days: 10 });
		expect(relativeLastRead('2026-03-08', '2026-03-09')).toEqual({ kind: 'yesterday' });
		expect(relativeLastRead('not-a-date', '2026-03-02')).toEqual({ kind: 'date', date: 'not-a-date' });
	});

	it('clamps share-bar widths and handles zero maximums', () => {
		expect(sharePercent(30, 60)).toBe(50);
		expect(sharePercent(90, 60)).toBe(100);
		expect(sharePercent(0, 60)).toBe(0);
		expect(sharePercent(30, 0)).toBe(0);
	});
});

describe('recent timeline buckets', () => {
	function dailyDay(date: string, books: RecentDaily['books']): RecentDaily {
		return {
			date, books, active_seconds: books.reduce((sum, book) => sum + book.active_seconds, 0),
			session_count: books.length
		};
	}

	it('keeps daily granularity for 7 and 30 days and preserves books', () => {
		const daily = [dailyDay('2026-03-01', [{ book_id: 2, active_seconds: 30 }]), dailyDay('2026-03-02', [])];
		expect(weeklyBuckets(daily, 7)).toEqual([
			{ key: '2026-03-01', label: '2026-03-01', start: '2026-03-01', end: '2026-03-01', active_seconds: 30, books: [{ book_id: 2, active_seconds: 30 }] },
			{ key: '2026-03-02', label: '2026-03-02', start: '2026-03-02', end: '2026-03-02', active_seconds: 0, books: [] }
		]);
		expect(weeklyBuckets(daily, 30)).toHaveLength(2);
	});

	it('rolls 90 days into at most 14 Monday-started ISO weeks with correct sums', () => {
		const daily: RecentDaily[] = [];
		for (let offset = 0; offset < 90; offset++) {
			const date = new Date(Date.UTC(2026, 2, 1 + offset)).toISOString().slice(0, 10);
			const books = offset % 7 === 0 ? [{ book_id: 3, active_seconds: 60 }, { book_id: 1, active_seconds: 30 }] : [];
			daily.push(dailyDay(date, books));
		}
		const buckets = weeklyBuckets(daily, 90);
		expect(buckets).toHaveLength(14);
		expect(buckets[0]).toMatchObject({ key: '2026-02-23', start: '2026-03-01', end: '2026-03-01', active_seconds: 90 });
		expect(buckets[0].books).toEqual([{ book_id: 3, active_seconds: 60 }, { book_id: 1, active_seconds: 30 }]);
		expect(buckets.every((bucket) => bucket.key.length === 10)).toBe(true);
		expect(buckets.reduce((sum, bucket) => sum + bucket.active_seconds, 0)).toBe(90 * Math.ceil(90 / 7));
	});

	it('normalizes stacked segments deterministically and ignores zero values', () => {
		expect(stackSegments([{ book_id: 2, active_seconds: 1 }, { book_id: 1, active_seconds: 3 }, { book_id: 3, active_seconds: 0 }]))
			.toEqual([
				{ book_id: 2, active_seconds: 1, start: 0, percent: 25 },
				{ book_id: 1, active_seconds: 3, start: 25, percent: 75 }
			]);
		expect(stackSegments([])).toEqual([]);
	});
});

describe('current reading buckets', () => {
	it('uses inclusive 7/8/30/31-day boundaries and treats never-read as inactive', () => {
		const today = '2026-03-31';
		expect(activityBucket('2026-03-24', today)).toBe('active');
		expect(activityBucket('2026-03-23', today)).toBe('slowing');
		expect(activityBucket('2026-03-01', today)).toBe('slowing');
		expect(activityBucket('2026-02-28', today)).toBe('inactive');
		expect(activityBucket(null, today)).toBe('inactive');
		expect(activityBucket('not-a-date', today)).toBe('inactive');
	});

	it('keeps server order within each bucket', () => {
		const row = (book_id: number, last_read: string | null): RecentCurrent => ({
			book_id, title: `Book ${book_id}`, authors: [], cover_url: null, last_read, last_session_at: null
		});
		const groups = groupCurrentBooks([
			row(1, '2026-03-31'), row(2, '2026-03-20'), row(3, null), row(4, '2026-03-30')
		], '2026-03-31');
		expect(groups.active.map((book) => book.book_id)).toEqual([1, 4]);
		expect(groups.slowing.map((book) => book.book_id)).toEqual([2]);
		expect(groups.inactive.map((book) => book.book_id)).toEqual([3]);
	});
});

describe('recent rhythm weeks', () => {
	it('includes clipped blank ISO-week columns and reuses the timeline week-start semantics', () => {
		const weeks = rhythmWeeks([
			{ week_start: '2026-03-02', book_id: 2, active_seconds: 30 },
			{ week_start: '2026-03-02', book_id: 1, active_seconds: 60 }
		], '2026-02-23', '2026-03-08');
		expect(weeks).toEqual([
			{ week_start: '2026-02-23', entries: [] },
			{ week_start: '2026-03-02', entries: [
				{ book_id: 1, active_seconds: 60 }, { book_id: 2, active_seconds: 30 }
			] }
		]);
	});
});

describe('recent milestone messages', () => {
	const base = { book_id: 7, title: 'A book', at: 1, date: '2026-03-02' } as const;

	it('assembles duration, calendar-day and percentage values with paraglide messages', () => {
		expect(milestoneMessage({ ...base, kind: 'finished', active_seconds: 42000, days: 18 }))
			.toBe('Finished A book — 11 h 40 min over 18 days');
		expect(milestoneMessage({ ...base, kind: 'started' })).toBe('Started A book');
		expect(milestoneMessage({ ...base, kind: 'returned', gap_days: 24 })).toBe('Returned to A book after 24 days');
		expect(milestoneMessage({ ...base, kind: 'progress', percentage: 0.5 })).toBe('Passed 50% of A book');
	});

	it('never renders undefined when sparse milestone fields are absent', () => {
		expect(milestoneMessage({ ...base, kind: 'finished' } as RecentMilestone)).toContain('0 days');
		expect(milestoneMessage({ ...base, kind: 'progress' } as RecentMilestone)).toContain('0%');
	});
});

describe('recent book comparison helpers', () => {
	const week = (start: string, seconds: number): RecentBookWeek => ({
		week_start: start, active_seconds: seconds, session_count: 1
	});

	it('compares the last two weeks and reports a missing baseline', () => {
		expect(weekDeltaPercent([week('2026-02-16', 1800), week('2026-02-23', 3600)])).toBe(100);
		expect(weekDeltaPercent([week('2026-02-16', 0), week('2026-02-23', 3600)])).toBeNull();
		expect(weekDeltaPercent([week('2026-02-16', 3600)])).toBeNull();
	});

	it('maps progress samples onto the selected x range and inverted y axis', () => {
		const progress: RecentBookProgress[] = [
			{ recorded_on: '2026-03-02', percentage: 0.5 },
			{ recorded_on: '2026-02-28', percentage: 0.25 },
			{ recorded_on: '2026-02-20', percentage: 0.9 },
			{ recorded_on: '2026-03-03', percentage: 0.1 },
			{ recorded_on: '2026-03-01', percentage: 1.5 }
		];
		expect(progressPoints(progress, '2026-02-27', '2026-03-02', 300, 100)).toEqual([
			{ recorded_on: '2026-02-28', percentage: 0.25, x: 100, y: 75 },
			{ recorded_on: '2026-03-02', percentage: 0.5, x: 300, y: 50 }
		]);
		expect(progressPoints(progress, '2026-03-02', '2026-03-02', 300, 100)).toEqual([]);
	});

	it('formats progress per hour with direction and no invented value', () => {
		expect(formatProgressPerHour(8.437)).toBe('+8.4');
		expect(formatProgressPerHour(-2)).toBe('−2.0');
		expect(formatProgressPerHour(0)).toBe('±0.0');
		expect(formatProgressPerHour(null)).toBe('');
	});
});
