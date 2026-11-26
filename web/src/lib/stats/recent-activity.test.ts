import { describe, expect, it } from 'vitest';
import {
	deltaPercent, formatDeltaPercent, progressGain, relativeLastRead, sharePercent, sortRecentBooks
} from './recent-activity.js';
import type { RecentBook } from './recent-activity-types.js';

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
