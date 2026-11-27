import { describe, expect, it } from 'vitest';
import {
	DEFAULT_DATE_FORMAT,
	DEFAULT_TIME_FORMAT,
	formatDateOnly,
	formatDateTime,
	formatTimeOnly,
	isDateFormat,
	isTimeFormat,
	previewDateTime,
	validateCustomDateFormat,
	validateCustomTimeFormat,
	type DateFormatSpec,
	type TimeFormatSpec
} from './datetime.js';

const presetDate = (id: 'iso' | 'short' | 'medium' | 'long' | 'full'): DateFormatSpec => ({ kind: 'preset', id });
const presetTime = (id: 'short' | '12h' | '12h_seconds' | '24h' | '24h_seconds'): TimeFormatSpec => ({ kind: 'preset', id });
const customDate = (pattern: string): DateFormatSpec => ({ kind: 'custom', pattern });
const customTime = (pattern: string): TimeFormatSpec => ({ kind: 'custom', pattern });

describe('display datetime presets', () => {
	it('formats the canonical target', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('medium'), time: presetTime('short')
		})).toBe('Nov 21, 2026, 11:06 AM');
	});

	it('uses the default date and time presets', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', { locale: 'en-US', timeZone: 'UTC' }))
			.toBe('Nov 21, 2026, 11:06 AM');
		expect(DEFAULT_DATE_FORMAT).toEqual({ kind: 'preset', id: 'medium' });
		expect(DEFAULT_TIME_FORMAT).toEqual({ kind: 'preset', id: 'short' });
	});

	it('formats ISO dates without time', () => {
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', date: presetDate('iso')
		})).toBe('2026-11-21');
	});

	it('does not shift date-only values across zones', () => {
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', timeZone: 'Pacific/Kiritimati', date: presetDate('medium')
		})).toBe('Nov 21, 2026');
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', timeZone: 'America/Adak', date: presetDate('medium')
		})).toBe('Nov 21, 2026');
	});

	it('uses the selected zone for timestamps', () => {
		expect(formatDateTime('2026-11-21T00:30:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', date: presetDate('medium'), time: presetTime('short')
		})).toBe('Nov 20, 2026, 7:30 PM');
		expect(formatDateOnly('2026-11-21T00:30:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', date: presetDate('medium')
		})).toBe('Nov 20, 2026');
	});

	it('formats localized Chinese date and time', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', {
			locale: 'zh-CN', timeZone: 'UTC', date: presetDate('medium'), time: presetTime('short')
		})).toBe('2026年11月21日 11:06');
	});

	it('formats date and time presets separately', () => {
		expect(formatDateOnly('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('long')
		})).toBe('November 21, 2026');
		expect(formatDateOnly('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('full')
		})).toBe('Saturday, November 21, 2026');
		expect(formatTimeOnly('2026-11-21T11:06:45Z', {
			locale: 'en-US', timeZone: 'UTC', time: presetTime('12h_seconds')
		})).toBe('11:06:45 AM');
		expect(formatTimeOnly('2026-11-21T11:06:45Z', {
			locale: 'en-US', timeZone: 'UTC', time: presetTime('24h_seconds')
		})).toBe('11:06:45');
	});

	it('handles DST boundaries through the selected zone', () => {
		expect(formatTimeOnly('2026-03-08T06:59:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', time: presetTime('12h')
		})).toBe('1:59 AM');
		expect(formatTimeOnly('2026-03-08T07:00:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', time: presetTime('12h')
		})).toBe('3:00 AM');
	});
});

describe('Excel-style custom patterns', () => {
	it('formats custom date patterns', () => {
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('dd-mmm-yyyy')
		})).toBe('21-Nov-2026');
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('dddd, mmmm d, yyyy')
		})).toBe('Saturday, November 21, 2026');
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('mm/dd/yy')
		})).toBe('11/21/26');
	});

	it('formats custom time patterns with and without day periods', () => {
		expect(formatTimeOnly('2026-11-21T11:06:45Z', {
			locale: 'en-US', timeZone: 'UTC', time: customTime('h:mm AM/PM')
		})).toBe('11:06 AM');
		expect(formatTimeOnly('2026-11-21T11:06:45Z', {
			locale: 'en-US', timeZone: 'UTC', time: customTime('h:mm:ss am/pm')
		})).toBe('11:06:45 AM');
		expect(formatTimeOnly('2026-11-21T11:06:45Z', {
			locale: 'en-US', timeZone: 'UTC', time: customTime('HH:mm:ss')
		})).toBe('11:06:45');
		expect(formatTimeOnly('2026-11-21T00:06:05Z', {
			locale: 'en-US', timeZone: 'UTC', time: customTime('HH:mm:ss')
		})).toBe('00:06:05');
	});

	it('combines custom date and time patterns', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('dd-mmm-yyyy'), time: customTime('HH:mm')
		})).toBe('21-Nov-2026 11:06');
	});

	it('supports quoted and escaped literals', () => {
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('"Weekday:" dddd')
		})).toBe('Weekday: Saturday');
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: customDate('yyyy\\-mm\\-dd')
		})).toBe('2026-11-21');
	});

	it('localizes names while keeping the custom layout', () => {
		expect(formatDateOnly('2026-11-21T00:00:00Z', {
			locale: 'zh-CN', timeZone: 'UTC', date: customDate('yyyy年m月d日 dddd')
		})).toBe('2026年11月21日 星期六');
	});

	it('validates custom patterns by context', () => {
		expect(validateCustomDateFormat('dd-mmm-yyyy')).toEqual({ ok: true });
		expect(validateCustomTimeFormat('h:mm AM/PM')).toEqual({ ok: true });
		expect(validateCustomDateFormat('h:mm AM/PM')).toEqual({ ok: false, error: 'time_token' });
		expect(validateCustomTimeFormat('yyyy-mm-dd')).toEqual({ ok: false, error: 'date_token' });
		expect(validateCustomDateFormat('')).toEqual({ ok: false, error: 'empty' });
		expect(validateCustomDateFormat('x'.repeat(65))).toEqual({ ok: false, error: 'too_long' });
		expect(validateCustomDateFormat('yyyy\nmm')).toEqual({ ok: false, error: 'control_character' });
	});

	it('recognizes valid format specs and rejects malformed values', () => {
		expect(isDateFormat({ kind: 'preset', id: 'medium' })).toBe(true);
		expect(isDateFormat({ kind: 'preset', id: 'nope' })).toBe(false);
		expect(isDateFormat({ kind: 'custom', pattern: 'dd-mmm-yyyy' })).toBe(true);
		expect(isDateFormat({ kind: 'custom', pattern: 'h:mm' })).toBe(false);
		expect(isTimeFormat({ kind: 'preset', id: '24h' })).toBe(true);
		expect(isTimeFormat({ kind: 'custom', pattern: 'HH:mm' })).toBe(true);
		expect(isTimeFormat({ kind: 'custom', pattern: 'yyyy-mm-dd' })).toBe(false);
		expect(isTimeFormat(null)).toBe(false);
	});
});

describe('previewDateTime', () => {
	it('renders a stable settings preview', () => {
		expect(previewDateTime('en-US', 'UTC', presetDate('medium'), presetTime('short')))
			.toBe('Nov 21, 2026, 11:06 AM');
		expect(previewDateTime('en-US', 'UTC', customDate('dd-mmm-yyyy'), customTime('HH:mm')))
			.toBe('21-Nov-2026 11:06');
	});
});
