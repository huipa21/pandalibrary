import { describe, expect, it } from 'vitest';
import {
	deltaPercent, formatDeltaPercent, formatTimeDelta, relativeLastRead,
	stackSegments, timelineBuckets
} from './recent-activity.js';
import type { RecentDaily } from './recent-activity-types.js';

describe('recent comparisons', () => {
	it('formats signed deltas and handles the no-baseline and flat cases', () => {
		expect(deltaPercent(5400, 1800)).toBe(200);
		expect(deltaPercent(1800, 5400)).toBe(-66.7);
		expect(deltaPercent(120, 0)).toBeNull();
		expect(formatDeltaPercent(18.4)).toBe('↑ 18%');
		expect(formatDeltaPercent(-18.6)).toBe('↓ 19%');
		expect(formatDeltaPercent(0)).toBe('±0%');
		expect(formatDeltaPercent(null)).toBe('');
	});

	it('formats signed hour/minute deltas and honours the missing baseline', () => {
		expect(formatTimeDelta(5400, 1800)).toBe('+1h 0m');
		expect(formatTimeDelta(1800, 5400)).toBe('−1h 0m');
		expect(formatTimeDelta(3660, 60)).toBe('+1h 0m');
		expect(formatTimeDelta(3661, 60)).toBe('+1h 0m');
		expect(formatTimeDelta(3600, 3600)).toBe('±0h 0m');
		expect(formatTimeDelta(3600, null)).toBeNull();
		expect(formatTimeDelta(3600, 0)).toBe('+1h 0m');
	});

	it('uses calendar-day differences across DST and falls back to ISO for invalid dates', () => {
		expect(relativeLastRead('2026-03-02', '2026-03-02')).toEqual({ kind: 'today' });
		expect(relativeLastRead('2026-03-01', '2026-03-02')).toEqual({ kind: 'yesterday' });
		expect(relativeLastRead('2026-02-20', '2026-03-02')).toEqual({ kind: 'days', days: 10 });
		expect(relativeLastRead('2026-03-08', '2026-03-09')).toEqual({ kind: 'yesterday' });
		expect(relativeLastRead('not-a-date', '2026-03-02')).toEqual({ kind: 'date', date: 'not-a-date' });
	});
});

describe('recent timeline buckets', () => {
	function dailyDay(date: string, books: RecentDaily['books']): RecentDaily {
		return {
			date, books, active_seconds: books.reduce((sum, book) => sum + book.active_seconds, 0)
		};
	}

	it('keeps daily granularity and preserves books', () => {
		const daily = [dailyDay('2026-03-01', [{ book_id: 2, active_seconds: 30 }]), dailyDay('2026-03-02', [])];
		expect(timelineBuckets(daily, 'day')).toEqual([
			{ key: '2026-03-01', label: '2026-03-01', start: '2026-03-01', end: '2026-03-01', active_seconds: 30, books: [{ book_id: 2, active_seconds: 30 }] },
			{ key: '2026-03-02', label: '2026-03-02', start: '2026-03-02', end: '2026-03-02', active_seconds: 0, books: [] }
		]);
		expect(timelineBuckets(daily, 'day')).toHaveLength(2);
	});

	it('collapses the same days into one ISO week in week mode', () => {
		const daily = [dailyDay('2026-03-02', [{ book_id: 2, active_seconds: 30 }]), dailyDay('2026-03-03', [])];
		expect(timelineBuckets(daily, 'day')).toHaveLength(2);
		expect(timelineBuckets(daily, 'week')).toEqual([
			{ key: '2026-03-02', label: '2026-03-02', start: '2026-03-02', end: '2026-03-03', active_seconds: 30, books: [{ book_id: 2, active_seconds: 30 }] }
		]);
	});

	it('collapses calendar months across a boundary in month mode with clipped start and end', () => {
		const daily = [
			dailyDay('2025-11-29', [{ book_id: 1, active_seconds: 60 }, { book_id: 2, active_seconds: 30 }]),
			dailyDay('2025-11-30', [{ book_id: 2, active_seconds: 45 }]),
			dailyDay('2025-12-01', []),
			dailyDay('2025-12-02', [{ book_id: 1, active_seconds: 120 }])
		];
		expect(timelineBuckets(daily, 'month')).toEqual([
			{
				key: '2025-11', label: '2025-11', start: '2025-11-29', end: '2025-11-30', active_seconds: 135,
				books: [{ book_id: 2, active_seconds: 75 }, { book_id: 1, active_seconds: 60 }]
			},
			{
				key: '2025-12', label: '2025-12', start: '2025-12-01', end: '2025-12-02', active_seconds: 120,
				books: [{ book_id: 1, active_seconds: 120 }]
			}
		]);
	});

	it('rolls a weekly series into at most 14 Monday-started ISO weeks with correct sums', () => {
		const daily: RecentDaily[] = [];
		for (let offset = 0; offset < 90; offset++) {
			const date = new Date(Date.UTC(2026, 2, 1 + offset)).toISOString().slice(0, 10);
			const books = offset % 7 === 0 ? [{ book_id: 3, active_seconds: 60 }, { book_id: 1, active_seconds: 30 }] : [];
			daily.push(dailyDay(date, books));
		}
		const buckets = timelineBuckets(daily, 'week');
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
