import { describe, expect, it } from 'vitest';
import {
	DEFAULT_DATE_FORMAT,
	DEFAULT_TIME_FORMAT,
	datePresetExample,
	formatDateOnly,
	formatDateTime,
	formatTimeOnly,
	isDateFormat,
	isTimeFormat,
	previewDateTime,
	timePresetExample,
	validateCustomDateFormat,
	validateCustomTimeFormat,
	type DateFormatSpec,
	type DatePreset,
	type TimeFormatSpec,
	type TimePreset
} from './datetime.js';

const presetDate = (id: DatePreset): DateFormatSpec => ({ kind: 'preset', id });
const presetTime = (id: TimePreset): TimeFormatSpec => ({ kind: 'preset', id });
const customDate = (pattern: string): DateFormatSpec => ({ kind: 'custom', pattern });
const customTime = (pattern: string): TimeFormatSpec => ({ kind: 'custom', pattern });

describe('display datetime presets', () => {
	it('formats the canonical target', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('medium'), time: presetTime('24h')
		})).toBe('11/21/2026 11:06');
	});

	it('uses the default date and time presets', () => {
		expect(formatDateTime('2016-11-27T16:40:25Z', { locale: 'en-US', timeZone: 'UTC' }))
			.toBe('Nov 27, 2016 4:40:25 PM');
		expect(DEFAULT_DATE_FORMAT).toEqual({ kind: 'preset', id: 'auto' });
		expect(DEFAULT_TIME_FORMAT).toEqual({ kind: 'preset', id: 'auto' });
	});

	it('renders the exact option examples', () => {
		expect(['iso', 'short', 'medium', 'long', 'full', 'zh'].map((id) => datePresetExample(id as DatePreset)))
			.toEqual(['2016-11-27', '2016/11/27', '11/27/2016', '2016-Nov-27', 'Nov-27-2016', '2016年11月27日']);
		expect(['24h', '12h', '24h_seconds', '12h_seconds', 'zh_24h', 'zh_24h_seconds', 'zh_12h', 'zh_12h_seconds']
			.map((id) => timePresetExample(id as TimePreset)))
			.toEqual(['16:40', '4:40 PM', '16:40:25', '4:40:25 PM', '16时40分', '16时40分25秒', '下午4时40分', '下午4时40分25秒']);
	});

	it('formats ISO dates without time', () => {
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', date: presetDate('iso')
		})).toBe('2026-11-21');
	});

	it('does not shift date-only values across zones', () => {
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', timeZone: 'Pacific/Kiritimati', date: presetDate('medium')
		})).toBe('11/21/2026');
		expect(formatDateOnly('2026-11-21', {
			locale: 'en-US', timeZone: 'America/Adak', date: presetDate('medium')
		})).toBe('11/21/2026');
	});

	it('uses the selected zone for timestamps', () => {
		expect(formatDateTime('2026-11-21T00:30:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', date: presetDate('medium'), time: presetTime('24h')
		})).toBe('11/20/2026 19:30');
		expect(formatDateOnly('2026-11-21T00:30:00Z', {
			locale: 'en-US', timeZone: 'America/New_York', date: presetDate('medium')
		})).toBe('11/20/2026');
	});

	it('formats Chinese date and time presets', () => {
		expect(formatDateTime('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('zh'), time: presetTime('zh_12h')
		})).toBe('2026年11月21日 上午11时06分');
		expect(formatTimeOnly('2026-11-21T16:20:15Z', {
			locale: 'en-US', timeZone: 'UTC', time: presetTime('zh_12h_seconds')
		})).toBe('下午4时20分15秒');
	});

	it('formats date and time presets separately', () => {
		expect(formatDateOnly('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('long')
		})).toBe('2026-Nov-21');
		expect(formatDateOnly('2026-11-21T11:06:00Z', {
			locale: 'en-US', timeZone: 'UTC', date: presetDate('full')
		})).toBe('Nov-21-2026');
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

describe('automatic formats', () => {
	it('follows the caller locale for the auto date and time presets', () => {
		expect(formatDateTime('2016-11-27T16:40:25Z', {
			locale: 'en', timeZone: 'UTC', date: presetDate('auto'), time: presetTime('auto')
		})).toBe('Nov 27, 2016 4:40:25 PM');
		expect(formatDateTime('2016-11-27T16:40:25Z', {
			locale: 'zh', timeZone: 'UTC', date: presetDate('auto'), time: presetTime('auto')
		})).toBe('2016年11月27日 16:40:25');
		expect(formatTimeOnly('2016-11-27T16:40:25Z', {
			locale: 'zh-CN', timeZone: 'UTC', time: presetTime('auto')
		})).toBe('16:40:25');
	});

	it('pins date-only auto values to UTC', () => {
		expect(formatDateOnly('2016-11-27', {
			locale: 'en', timeZone: 'Pacific/Kiritimati', date: presetDate('auto')
		})).toBe('Nov 27, 2016');
		expect(formatDateOnly('2016-11-27', {
			locale: 'en', timeZone: 'America/Adak', date: presetDate('auto')
		})).toBe('Nov 27, 2016');
	});

	it('recognizes auto as a valid preset id', () => {
		expect(isDateFormat(presetDate('auto'))).toBe(true);
		expect(isTimeFormat(presetTime('auto'))).toBe(true);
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
		expect(isDateFormat({ kind: 'preset', id: 'zh' })).toBe(true);
		expect(isDateFormat({ kind: 'preset', id: 'nope' })).toBe(false);
		expect(isDateFormat({ kind: 'custom', pattern: 'dd-mmm-yyyy' })).toBe(true);
		expect(isDateFormat({ kind: 'custom', pattern: 'h:mm' })).toBe(false);
		expect(isTimeFormat({ kind: 'preset', id: '24h' })).toBe(true);
		expect(isTimeFormat({ kind: 'preset', id: 'zh_12h_seconds' })).toBe(true);
		expect(isTimeFormat({ kind: 'custom', pattern: 'HH:mm' })).toBe(true);
		expect(isTimeFormat({ kind: 'custom', pattern: 'yyyy-mm-dd' })).toBe(false);
		expect(isTimeFormat(null)).toBe(false);
	});
});

describe('previewDateTime', () => {
	it('renders a stable settings preview', () => {
		expect(previewDateTime('UTC', presetDate('medium'), presetTime('24h')))
			.toBe('11/27/2016 16:40');
		expect(previewDateTime('UTC', customDate('dd-mmm-yyyy'), customTime('HH:mm')))
			.toBe('27-Nov-2016 16:40');
	});
});
