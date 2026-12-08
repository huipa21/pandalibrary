/**
 * Display date/time policy.
 *
 * Format specs are stored as stable IDs or custom Excel-style patterns. They never contain
 * localized labels, resolved time zones, or `Intl` option objects. Rendering is centralized
 * here so every screen uses the same date, time, and time-zone semantics.
 */

export const DATE_PRESETS = ['auto', 'iso', 'short', 'medium', 'long', 'full', 'zh'] as const;
export const TIME_PRESETS = [
	'auto',
	'short',
	'12h',
	'12h_seconds',
	'24h',
	'24h_seconds',
	'zh_24h',
	'zh_24h_seconds',
	'zh_12h',
	'zh_12h_seconds'
] as const;
/** Presets shown in settings. `short` is retained only for older saved preferences. */
export const TIME_PRESET_OPTIONS = [
	'24h',
	'12h',
	'24h_seconds',
	'12h_seconds',
	'zh_24h',
	'zh_24h_seconds',
	'zh_12h',
	'zh_12h_seconds'
] as const;

export type DatePreset = (typeof DATE_PRESETS)[number];
export type TimePreset = (typeof TIME_PRESETS)[number];

export type DateFormatSpec =
	| { readonly kind: 'preset'; readonly id: DatePreset }
	| { readonly kind: 'custom'; readonly pattern: string };

export type TimeFormatSpec =
	| { readonly kind: 'preset'; readonly id: TimePreset }
	| { readonly kind: 'custom'; readonly pattern: string };

export interface DateTimeFormatOptions {
	readonly locale?: string;
	readonly timeZone?: string;
	readonly date?: DateFormatSpec;
	readonly time?: TimeFormatSpec;
}

export const DEFAULT_DATE_FORMAT: DateFormatSpec = { kind: 'preset', id: 'auto' };
export const DEFAULT_TIME_FORMAT: TimeFormatSpec = { kind: 'preset', id: 'auto' };

interface PresetDefinition {
	readonly pattern: string;
	readonly locale: string;
}

const DATE_PRESET_DEFINITIONS: Record<DatePreset, PresetDefinition> = {
	auto: { pattern: '', locale: 'en-US' },
	iso: { pattern: 'yyyy-mm-dd', locale: 'en-US' },
	short: { pattern: 'yyyy/mm/dd', locale: 'en-US' },
	medium: { pattern: 'mm/dd/yyyy', locale: 'en-US' },
	long: { pattern: 'yyyy-mmm-dd', locale: 'en-US' },
	full: { pattern: 'mmm-dd-yyyy', locale: 'en-US' },
	zh: { pattern: 'yyyy年mm月dd日', locale: 'zh-CN' }
};

const TIME_PRESET_DEFINITIONS: Record<TimePreset, PresetDefinition> = {
	auto: { pattern: '', locale: 'en-US' },
	short: { pattern: 'HH:mm', locale: 'en-US' },
	'12h': { pattern: 'h:mm AM/PM', locale: 'en-US' },
	'12h_seconds': { pattern: 'h:mm:ss AM/PM', locale: 'en-US' },
	'24h': { pattern: 'HH:mm', locale: 'en-US' },
	'24h_seconds': { pattern: 'HH:mm:ss', locale: 'en-US' },
	zh_24h: { pattern: 'HH时mm分', locale: 'zh-CN' },
	zh_24h_seconds: { pattern: 'HH时mm分ss秒', locale: 'zh-CN' },
	zh_12h: { pattern: 'AM/PMh时mm分', locale: 'zh-CN' },
	zh_12h_seconds: { pattern: 'AM/PMh时mm分ss秒', locale: 'zh-CN' }
};

const MAX_CUSTOM_PATTERN_LENGTH = 64;
const CONTROL_CHARACTERS = /[\u0000-\u001f\u007f]/;
const DATE_TOKEN = /^(yyyy|yy|mmmm|mmm|mm|m|dddd|ddd|dd|d)/i;
const TIME_TOKEN = /^(AM\/PM|hh|h|mm|m|ss|s)/i;
const DATE_ONLY = /^\d{4}-\d{2}-\d{2}$/;

interface FormatterSet {
	readonly long: Intl.DateTimeFormat;
	readonly short: Intl.DateTimeFormat;
	readonly numeric: Intl.DateTimeFormat;
	readonly hour12: Intl.DateTimeFormat;
	readonly hour24: Intl.DateTimeFormat;
}

type CachedFormatter = FormatterSet | Intl.DateTimeFormat;

const formatterCache = new Map<string, CachedFormatter>();

function localeTag(locale: string): string {
	if (locale === 'en') return 'en-US';
	if (locale === 'zh') return 'zh-CN';
	return locale || 'en-US';
}

function formatterSet(locale: string, timeZone: string | undefined): FormatterSet {
	const key = `${localeTag(locale)}|${timeZone ?? ''}`;
	const cached = formatterCache.get(key);
	if (cached && !(cached instanceof Intl.DateTimeFormat)) return cached;
	const base: Intl.DateTimeFormatOptions = {
		timeZone,
		year: 'numeric',
		month: 'long',
		day: 'numeric',
		weekday: 'long',
		hour: 'numeric',
		minute: '2-digit',
		second: '2-digit'
	};
	const set: FormatterSet = {
		long: new Intl.DateTimeFormat(localeTag(locale), base),
		short: new Intl.DateTimeFormat(localeTag(locale), {
			...base, month: 'short', weekday: 'short'
		}),
		numeric: new Intl.DateTimeFormat(localeTag(locale), {
			...base, month: 'numeric', day: 'numeric', weekday: undefined
		}),
		hour12: new Intl.DateTimeFormat(localeTag(locale), {
			timeZone, hour: 'numeric', minute: '2-digit', second: '2-digit', hour12: true
		}),
		hour24: new Intl.DateTimeFormat(localeTag(locale), {
			timeZone, hour: 'numeric', minute: '2-digit', second: '2-digit', hourCycle: 'h23'
		})
	};
	formatterCache.set(key, set);
	return set;
}

/** `auto` follows the caller's locale rather than a preset's fixed locale. */
function autoFormatter(
	locale: string,
	timeZone: string | undefined,
	kind: 'date' | 'time'
): Intl.DateTimeFormat {
	const key = `${localeTag(locale)}|${timeZone ?? ''}|auto-${kind}`;
	const cached = formatterCache.get(key);
	if (cached instanceof Intl.DateTimeFormat) return cached;
	const formatter = new Intl.DateTimeFormat(localeTag(locale), kind === 'date'
		? { timeZone, dateStyle: 'medium' }
		: { timeZone, timeStyle: 'medium' });
	formatterCache.set(key, formatter);
	return formatter;
}

function part(parts: Intl.DateTimeFormatPart[], type: Intl.DateTimeFormatPartTypes): string {
	return parts.find((item) => item.type === type)?.value ?? '';
}

function pad(value: string): string {
	return value.padStart(2, '0');
}

function tokenize(pattern: string, kind: 'date' | 'time'): string[] {
	const tokens: string[] = [];
	let index = 0;
	while (index < pattern.length) {
		const char = pattern[index];
		if (char === '"') {
			const end = pattern.indexOf('"', index + 1);
			if (end < 0) {
				tokens.push(pattern.slice(index + 1));
				break;
			}
			tokens.push(pattern.slice(index + 1, end));
			index = end + 1;
			continue;
		}
		if (char === '\\') {
			const next = pattern[index + 1];
			if (next !== undefined) tokens.push(next);
			index += 2;
			continue;
		}
		const rest = pattern.slice(index);
		const match = (kind === 'date' ? DATE_TOKEN : TIME_TOKEN).exec(rest);
		if (match) {
			tokens.push(match[1]);
			index += match[1].length;
			continue;
		}
		tokens.push(char);
		index += 1;
	}
	return tokens;
}

function hasDayPeriod(pattern: string): boolean {
	return /AM\/PM/i.test(pattern);
}

function customPattern(
	pattern: string,
	date: Date,
	locale: string,
	timeZone: string | undefined,
	kind: 'date' | 'time'
): string {
	const set = formatterSet(locale, timeZone);
	const long = set.long.formatToParts(date);
	const short = set.short.formatToParts(date);
	const numeric = set.numeric.formatToParts(date);
	const twelve = set.hour12.formatToParts(date);
	const twentyFour = set.hour24.formatToParts(date);
	const useDayPeriod = kind === 'time' && hasDayPeriod(pattern);
	const hourParts = useDayPeriod ? twelve : twentyFour;
	const hour = part(hourParts, 'hour');
	const minute = part(hourParts, 'minute');
	const second = part(hourParts, 'second');
	const month = part(numeric, 'month');
	const day = part(numeric, 'day');
	const weekdayLong = part(long, 'weekday');
	const weekdayShort = part(short, 'weekday');
	const monthLong = part(long, 'month');
	const monthShort = part(short, 'month');
	const dayPeriod = part(twelve, 'dayPeriod') || (Number(hour) < 12 ? 'AM' : 'PM');
	const yearValue = part(numeric, 'year');

	return tokenize(pattern, kind).map((token) => {
		switch (token.toLowerCase()) {
			case 'yyyy': return yearValue;
			case 'yy': return yearValue.slice(-2);
			case 'mmmm': return monthLong;
			case 'mmm': return monthShort;
			case 'mm': return kind === 'date' ? pad(month) : pad(minute);
			case 'm': return kind === 'date' ? month : minute;
			case 'dddd': return weekdayLong;
			case 'ddd': return weekdayShort;
			case 'dd': return pad(day);
			case 'd': return day;
			case 'hh': return pad(hour);
			case 'h': return hour;
			case 'ss': return pad(second);
			case 's': return second;
			case 'am/pm': return dayPeriod;
			default: return token;
		}
	}).join('');
}

function parseDateValue(value: Date | string | number): { date: Date; dateOnly: boolean } {
	if (value instanceof Date) return { date: value, dateOnly: false };
	if (typeof value === 'number') return { date: new Date(value), dateOnly: false };
	const dateOnly = DATE_ONLY.test(value);
	if (dateOnly) {
		const calendar = new Date(`${value}T00:00:00.000Z`);
		if (!Number.isFinite(calendar.getTime()) || calendar.toISOString().slice(0, 10) !== value) {
			throw new RangeError('Invalid ISO date.');
		}
		return { date: calendar, dateOnly: true };
	}
	const date = new Date(value);
	return { date, dateOnly: false };
}

function requireDate(value: Date): Date {
	if (!Number.isFinite(value.getTime())) throw new RangeError('Invalid date.');
	return value;
}

function datePart(
	value: Date | string | number,
	format: DateFormatSpec,
	locale: string,
	timeZone: string | undefined
): { text: string; dateOnly: boolean } {
	const parsed = parseDateValue(value);
	const date = requireDate(parsed.date);
	const zone = parsed.dateOnly ? 'UTC' : timeZone;
	if (format.kind === 'custom') {
		return { text: customPattern(format.pattern, date, locale, zone, 'date'), dateOnly: parsed.dateOnly };
	}
	if (format.id === 'auto') {
		return {
			text: autoFormatter(locale, zone, 'date').format(date),
			dateOnly: parsed.dateOnly
		};
	}
	const preset = DATE_PRESET_DEFINITIONS[format.id];
	return {
		text: customPattern(preset.pattern, date, preset.locale, zone, 'date'),
		dateOnly: parsed.dateOnly
	};
}

function timePart(
	value: Date | string | number,
	format: TimeFormatSpec,
	locale: string,
	timeZone: string | undefined
): string {
	const parsed = parseDateValue(value);
	const date = requireDate(parsed.date);
	const zone = parsed.dateOnly ? 'UTC' : timeZone;
	if (format.kind === 'custom') return customPattern(format.pattern, date, locale, zone, 'time');
	if (format.id === 'auto') return autoFormatter(locale, zone, 'time').format(date);
	const preset = TIME_PRESET_DEFINITIONS[format.id];
	return customPattern(preset.pattern, date, preset.locale, zone, 'time');
}

/** Formats a full timestamp with the selected date and time presets/patterns. */
export function formatDateTime(
	value: Date | string | number,
	options: DateTimeFormatOptions = {}
): string {
	const locale = options.locale ?? 'en-US';
	const dateFormat = options.date ?? DEFAULT_DATE_FORMAT;
	const timeFormat = options.time ?? DEFAULT_TIME_FORMAT;
	const date = datePart(value, dateFormat, locale, options.timeZone);
	return `${date.text} ${timePart(value, timeFormat, locale, options.timeZone)}`;
}

/** Formats a calendar date without a time. Date-only ISO values are pinned to UTC. */
export function formatDateOnly(
	value: Date | string | number,
	options: DateTimeFormatOptions = {}
): string {
	return datePart(value, options.date ?? DEFAULT_DATE_FORMAT, options.locale ?? 'en-US', options.timeZone).text;
}

/** Formats a clock time without a date. */
export function formatTimeOnly(
	value: Date | string | number,
	options: DateTimeFormatOptions = {}
): string {
	return timePart(value, options.time ?? DEFAULT_TIME_FORMAT, options.locale ?? 'en-US', options.timeZone);
}

/** A deterministic example for a date preset, used as its setting label. */
export function datePresetExample(id: DatePreset): string {
	return datePart('2016-11-27', { kind: 'preset', id }, 'en-US', 'UTC').text;
}

/** A deterministic example for a time preset, used as its setting label. */
export function timePresetExample(id: TimePreset): string {
	return timePart('2016-11-27T16:40:25Z', { kind: 'preset', id }, 'en-US', 'UTC');
}

/** A deterministic preview for settings screens. */
export function previewDateTime(
	timeZone = 'UTC',
	date: DateFormatSpec = DEFAULT_DATE_FORMAT,
	time: TimeFormatSpec = DEFAULT_TIME_FORMAT,
	locale = 'en-US'
): string {
	return formatDateTime('2016-11-27T16:40:25Z', { locale, timeZone, date, time });
}

export function isDateFormat(value: unknown): value is DateFormatSpec {
	if (!isRecord(value) || !('kind' in value)) return false;
	if (value.kind === 'preset') return typeof value.id === 'string' && DATE_PRESETS.includes(value.id as DatePreset);
	return value.kind === 'custom' && validateCustomDateFormat(value.pattern).ok;
}

export function isTimeFormat(value: unknown): value is TimeFormatSpec {
	if (!isRecord(value) || !('kind' in value)) return false;
	if (value.kind === 'preset') return typeof value.id === 'string' && TIME_PRESETS.includes(value.id as TimePreset);
	return value.kind === 'custom' && validateCustomTimeFormat(value.pattern).ok;
}

export interface PatternValidation {
	readonly ok: boolean;
	readonly error?: 'empty' | 'too_long' | 'control_character' | 'date_token' | 'time_token' | 'missing_token';
}

type ScannedKind = 'date' | 'time' | 'ambiguous';

const COMBINED_TOKENS: Array<{ token: string; kind: ScannedKind }> = [
	{ token: 'AM/PM', kind: 'time' },
	{ token: 'yyyy', kind: 'date' },
	{ token: 'yy', kind: 'date' },
	{ token: 'mmmm', kind: 'date' },
	{ token: 'mmm', kind: 'date' },
	{ token: 'dddd', kind: 'date' },
	{ token: 'ddd', kind: 'date' },
	{ token: 'dd', kind: 'date' },
	{ token: 'd', kind: 'date' },
	{ token: 'hh', kind: 'time' },
	{ token: 'h', kind: 'time' },
	{ token: 'mm', kind: 'ambiguous' },
	{ token: 'm', kind: 'ambiguous' },
	{ token: 'ss', kind: 'time' },
	{ token: 's', kind: 'time' }
];

function scanTokens(pattern: string): ScannedKind[] {
	const kinds: ScannedKind[] = [];
	let index = 0;
	while (index < pattern.length) {
		const character = pattern[index];
		if (character === '"') {
			const end = pattern.indexOf('"', index + 1);
			index = end < 0 ? pattern.length : end + 1;
			continue;
		}
		if (character === '\\') {
			index += 2;
			continue;
		}
		const rest = pattern.slice(index);
		const match = COMBINED_TOKENS.find(({ token }) => rest.toLowerCase().startsWith(token.toLowerCase()));
		if (match) {
			kinds.push(match.kind);
			index += match.token.length;
			continue;
		}
		index += 1;
	}
	return kinds;
}

function validatePattern(pattern: unknown, kind: 'date' | 'time'): PatternValidation {
	if (typeof pattern !== 'string' || pattern.trim() === '') return { ok: false, error: 'empty' };
	if (pattern.length > MAX_CUSTOM_PATTERN_LENGTH) return { ok: false, error: 'too_long' };
	if (CONTROL_CHARACTERS.test(pattern)) return { ok: false, error: 'control_character' };
	const kinds = scanTokens(pattern.trim());
	const hasDate = kinds.includes('date');
	const hasTime = kinds.includes('time');
	const hasAmbiguous = kinds.includes('ambiguous');
	if (kind === 'date' && hasTime) return { ok: false, error: 'time_token' };
	if (kind === 'time' && hasDate) return { ok: false, error: 'date_token' };
	if (kind === 'date' && !hasDate && !hasAmbiguous) return { ok: false, error: 'missing_token' };
	if (kind === 'time' && !hasTime && !hasAmbiguous) return { ok: false, error: 'missing_token' };
	return { ok: true };
}

export function validateCustomDateFormat(pattern: unknown): PatternValidation {
	return validatePattern(pattern, 'date');
}

export function validateCustomTimeFormat(pattern: unknown): PatternValidation {
	return validatePattern(pattern, 'time');
}

function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}
