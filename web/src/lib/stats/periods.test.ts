import { describe, expect, it } from 'vitest';
import {
	MONTH_OPTION_COUNT,
	WEEK_OPTION_COUNT,
	buildMonthOptions,
	buildWeekOptions,
	currentPeriod,
	formatDayMonth,
	formatPeriodRange,
	periodAnchor,
	periodEnd,
	weekAnchor
} from './periods.js';

const UTC = 'UTC';

describe('period anchors', () => {
	it('resolves weeks to the containing ISO Monday', () => {
		expect(weekAnchor('2026-02-16')).toBe('2026-02-16');
		expect(weekAnchor('2026-02-19')).toBe('2026-02-16');
		expect(weekAnchor('2026-02-22')).toBe('2026-02-16'); // Sunday still belongs to the Monday week.
		expect(weekAnchor('2026-03-01')).toBe('2026-02-23');
	});

	it('snaps months and years to their first day', () => {
		expect(periodAnchor('month', '2026-02-22')).toBe('2026-02-01');
		expect(periodAnchor('year', '2026-02-22')).toBe('2026-01-01');
		expect(periodAnchor('week', '2026-02-22')).toBe('2026-02-16');
	});

	it('ends every unit on its real last calendar date', () => {
		expect(periodEnd('week', '2026-02-16')).toBe('2026-02-22');
		expect(periodEnd('month', '2026-02-01')).toBe('2026-02-28');
		expect(periodEnd('month', '2024-02-01')).toBe('2024-02-29');
		expect(periodEnd('month', '2026-12-01')).toBe('2026-12-31');
		expect(periodEnd('year', '2026-01-01')).toBe('2026-12-31');
	});

	it('takes the current period from the display zone rather than UTC', () => {
		const lateEvening = new Date('2026-03-02T02:00:00Z');
		expect(currentPeriod('week', lateEvening, UTC)).toEqual({ unit: 'week', anchor: '2026-03-02' });
		expect(currentPeriod('week', lateEvening, 'America/New_York')).toEqual({ unit: 'week', anchor: '2026-02-23' });
		expect(currentPeriod('month', lateEvening, 'America/New_York')).toEqual({ unit: 'month', anchor: '2026-03-01' });
		expect(currentPeriod('year', lateEvening, UTC)).toEqual({ unit: 'year', anchor: '2026-01-01' });
	});
});

describe('period option lists', () => {
	const now = new Date('2026-02-19T12:00:00Z');

	it('lists 52 numbered weeks newest first with resolved dates in every label', () => {
		const weeks = buildWeekOptions(now, UTC, 'en');
		expect(weeks).toHaveLength(WEEK_OPTION_COUNT);
		expect(weeks[0]).toEqual({ anchor: '2026-02-16', label: '1 - Feb 16 - Feb 22' });
		expect(weeks[1]).toEqual({ anchor: '2026-02-09', label: '2 - Feb 9 - Feb 15' });
		expect(weeks[51]).toEqual({ anchor: '2025-02-24', label: '52 - Feb 24 - Mar 2' });
	});

	it('lists the current month plus the 23 previous ones, across year boundaries', () => {
		const months = buildMonthOptions(now, UTC, 'en');
		expect(months).toHaveLength(MONTH_OPTION_COUNT);
		expect(months[0]).toEqual({ anchor: '2026-02-01', label: 'Feb 2026' });
		expect(months[1]).toEqual({ anchor: '2026-01-01', label: 'Jan 2026' });
		expect(months[2]).toEqual({ anchor: '2025-12-01', label: 'Dec 2025' });
		expect(months[23]).toEqual({ anchor: '2024-03-01', label: 'Mar 2024' });
	});

	it('keeps option anchors unique and descending', () => {
		for (const options of [buildWeekOptions(now, UTC, 'en'), buildMonthOptions(now, UTC, 'en')]) {
			const anchors = options.map((option) => option.anchor);
			expect(new Set(anchors).size).toBe(anchors.length);
			expect(anchors).toEqual(anchors.toSorted().reverse());
		}
	});
});

describe('period range text', () => {
	it('formats the resolved range of every unit', () => {
		expect(formatPeriodRange('week', '2026-02-16', 'en')).toBe('Feb 16 - Feb 22, 2026');
		expect(formatPeriodRange('month', '2026-02-01', 'en')).toBe('Feb 1 - Feb 28, 2026');
		expect(formatPeriodRange('year', '2026-01-01', 'en')).toBe('Jan 1 - Dec 31, 2026');
	});

	it('formats dates in UTC so a zone cannot shift them, and localizes month names', () => {
		expect(formatDayMonth('2026-02-16', 'en')).toBe('Feb 16');
		expect(formatPeriodRange('year', '2026-01-01', 'zh')).toBe('1月1日 - 2026年12月31日');
	});
});
