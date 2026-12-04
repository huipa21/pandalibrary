import * as m from '#lib/paraglide/messages.js';
import { addDays, dayNumber, formatCalendar, rangeEndingToday } from './api.js';

/** Interval the Recent Reading panel can be pinned to. */
export type PeriodUnit = 'week' | 'month' | 'year';

/** A period start date: an ISO Monday, the 1st of a month, or January 1st. */
export interface Period {
	unit: PeriodUnit;
	anchor: string;
}

export interface PeriodOption {
	anchor: string;
	label: string;
}

export const PERIOD_UNITS = ['week', 'month', 'year'] as const satisfies readonly PeriodUnit[];
export const WEEK_OPTION_COUNT = 52;
export const MONTH_OPTION_COUNT = 24;

const MS_PER_DAY = 86_400_000;

/** UTC midnight of a canonical date, so a display zone can never shift a label by a day. */
function utcInstant(value: string): Date {
	const days = dayNumber(value);
	if (days === null) throw new RangeError(`Invalid calendar date: ${value}`);
	return new Date(days * MS_PER_DAY);
}

function isoDate(year: number, month: number, day: number): string {
	return `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}-${String(day).padStart(2, '0')}`;
}

function isoDateOf(date: Date): string {
	return isoDate(date.getUTCFullYear(), date.getUTCMonth() + 1, date.getUTCDate());
}

/**
 * ISO Monday of the week containing the date. `isoWeekStart` in `recent-activity.ts` is
 * module-private, so the three calendar lines are repeated here instead of exporting it.
 */
export function weekAnchor(date: string): string {
	const days = dayNumber(date);
	if (days === null) throw new RangeError(`Invalid calendar date: ${date}`);
	const weekday = ((days + 4) % 7 + 7) % 7; // 1970-01-01 was a Thursday, so Monday is 0.
	return addDays(date, -((weekday + 6) % 7));
}

/** The start of the period that contains a calendar date. */
export function periodAnchor(unit: PeriodUnit, date: string): string {
	switch (unit) {
		case 'week':
			return weekAnchor(date);
		case 'month':
			return `${date.slice(0, 7)}-01`;
		default:
			return `${date.slice(0, 4)}-01-01`;
	}
}

/** The last calendar date of a period, so a range can be rendered without further date math. */
export function periodEnd(unit: PeriodUnit, anchor: string): string {
	switch (unit) {
		case 'week':
			return addDays(anchor, 6);
		case 'month': {
			const start = utcInstant(anchor);
			const next = new Date(Date.UTC(start.getUTCFullYear(), start.getUTCMonth() + 1, 1));
			return addDays(isoDateOf(next), -1);
		}
		default:
			return `${anchor.slice(0, 4)}-12-31`;
	}
}

/** The period containing today in the requested zone, which is always option 1 / the current one. */
export function currentPeriod(unit: PeriodUnit, now: Date, timeZone: string): Period {
	return { unit, anchor: periodAnchor(unit, rangeEndingToday(1, now, timeZone).to) };
}

/** Short month-and-day label ("Feb 16") for option labels and range starts. */
export function formatDayMonth(value: string, locale: string): string {
	return new Intl.DateTimeFormat(locale, { month: 'short', day: 'numeric', timeZone: 'UTC' }).format(utcInstant(value));
}

/** Range text beside the Current Reading heading, e.g. "Feb 16 - Feb 22, 2026". */
export function formatPeriodRange(unit: PeriodUnit, anchor: string, locale: string): string {
	return m['stats.recent.period.range']({
		from: formatDayMonth(anchor, locale),
		to: formatCalendar(periodEnd(unit, anchor), locale)
	});
}

/** Numbered weeks newest first; every label resolves its own dates so "1" is unambiguous. */
export function buildWeekOptions(now: Date, timeZone: string, locale: string): PeriodOption[] {
	const first = currentPeriod('week', now, timeZone).anchor;
	return Array.from({ length: WEEK_OPTION_COUNT }, (_, index) => {
		const anchor = addDays(first, -7 * index);
		const label = m['stats.recent.period.week']({
			n: index + 1,
			from: formatDayMonth(anchor, locale),
			to: formatDayMonth(addDays(anchor, 6), locale)
		});
		return { anchor, label };
	});
}

/** The current month plus the 23 previous ones, newest first. */
export function buildMonthOptions(now: Date, timeZone: string, locale: string): PeriodOption[] {
	const first = utcInstant(currentPeriod('month', now, timeZone).anchor);
	const monthName = new Intl.DateTimeFormat(locale, { month: 'short', timeZone: 'UTC' });
	return Array.from({ length: MONTH_OPTION_COUNT }, (_, index) => {
		const anchor = isoDateOf(new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() - index, 1)));
		const label = m['stats.recent.period.month']({
			month: monthName.format(utcInstant(anchor)),
			year: anchor.slice(0, 4)
		});
		return { anchor, label };
	});
}
