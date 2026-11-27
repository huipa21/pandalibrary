import {
	DATE_PRESETS,
	TIME_PRESETS,
	isDateFormat,
	isTimeFormat,
	type DateFormatSpec,
	type TimeFormatSpec
} from './datetime.js';

export const AUTO = 'auto' as const;
export const DISPLAY_SETTINGS_KEY = 'display.preferences.v1';
export const FORMAT_LOCALES = ['en-US', 'en-GB', 'zh-CN', 'zh-TW'] as const;
export type FormatLocale = (typeof FORMAT_LOCALES)[number];
export type FormatLocalePreference = typeof AUTO | FormatLocale;

export interface DisplaySettings {
	readonly version: 1;
	readonly time_zone: string;
	readonly format_locale: FormatLocalePreference;
	readonly date_format: DateFormatSpec;
	readonly time_format: TimeFormatSpec;
}

export interface DisplayOverrides {
	readonly version: 1;
	readonly time_zone?: string | null;
	readonly format_locale?: FormatLocalePreference | null;
	readonly date_format?: DateFormatSpec | null;
	readonly time_format?: TimeFormatSpec | null;
}

export interface ResolvedDisplay {
	readonly timeZone: string;
	readonly formatLocale: FormatLocale;
	readonly dateFormat: DateFormatSpec;
	readonly timeFormat: TimeFormatSpec;
}

export const DEFAULT_DISPLAY_SETTINGS: DisplaySettings = {
	version: 1,
	time_zone: AUTO,
	format_locale: AUTO,
	date_format: { kind: 'preset', id: 'medium' },
	time_format: { kind: 'preset', id: 'short' }
};

const EN_GB_REGIONS = new Set(['gb', 'au', 'nz', 'ie', 'za', 'in']);

export function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function isFormatLocale(value: unknown): value is FormatLocale {
	return typeof value === 'string' && (FORMAT_LOCALES as readonly string[]).includes(value);
}

export function isTimeZone(value: unknown): value is string {
	if (value === AUTO) return true;
	if (typeof value !== 'string' || value === '' || value === 'Local') return false;
	if (value.length > 255 || value.trim() !== value) return false;
	try {
		new Intl.DateTimeFormat('en-US', { timeZone: value }).format(0);
		return true;
	} catch {
		return false;
	}
}

export function isDisplaySettings(value: unknown): value is DisplaySettings {
	if (!isRecord(value) || value.version !== 1) return false;
	return (
		isTimeZone(value.time_zone) &&
		(value.format_locale === AUTO || isFormatLocale(value.format_locale)) &&
		isDateFormat(value.date_format) &&
		isTimeFormat(value.time_format)
	);
}

export function isDisplayOverrides(value: unknown): value is DisplayOverrides {
	if (!isRecord(value) || value.version !== 1) return false;
	const field = (key: string): unknown => value[key];
	if (field('time_zone') !== undefined && field('time_zone') !== null && !isTimeZone(field('time_zone'))) {
		return false;
	}
	if (
		field('format_locale') !== undefined &&
		field('format_locale') !== null &&
		field('format_locale') !== AUTO &&
		!isFormatLocale(field('format_locale'))
	) {
		return false;
	}
	if (field('date_format') !== undefined && field('date_format') !== null && !isDateFormat(field('date_format'))) {
		return false;
	}
	if (field('time_format') !== undefined && field('time_format') !== null && !isTimeFormat(field('time_format'))) {
		return false;
	}
	return true;
}

/** Returns validated settings, or defaults when the payload is invalid. */
export function normalizeDisplaySettings(value: unknown): DisplaySettings {
	return isDisplaySettings(value) ? value : DEFAULT_DISPLAY_SETTINGS;
}

/** Throws on an invalid server response so callers can keep a known-good cache. */
export function parseDisplaySettings(value: unknown): DisplaySettings {
	if (!isDisplaySettings(value)) throw new Error('Invalid display settings response.');
	return value;
}

/** Parses a synced user preference row. Invalid rows are ignored. */
export function parseDisplayOverrides(value: unknown): DisplayOverrides | null {
	if (!isRecord(value) || value.version !== 1) return null;
	const candidate: DisplayOverrides = {
		version: 1,
		time_zone: value.time_zone === undefined ? undefined : (value.time_zone as string | null),
		format_locale:
			value.format_locale === undefined ? undefined : (value.format_locale as FormatLocalePreference | null),
		date_format: value.date_format === undefined ? undefined : (value.date_format as DateFormatSpec | null),
		time_format: value.time_format === undefined ? undefined : (value.time_format as TimeFormatSpec | null)
	};
	return isDisplayOverrides(candidate) ? candidate : null;
}

export function browserTimeZone(): string {
	try {
		const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		return isTimeZone(zone) && zone !== AUTO ? zone : 'UTC';
	} catch {
		return 'UTC';
	}
}

export function browserLanguages(): string[] {
	if (typeof navigator === 'undefined') return [];
	const languages = Array.isArray(navigator.languages) ? navigator.languages : [];
	return [...languages, navigator.language].filter((item): item is string => Boolean(item));
}

export function formatLocaleFromLanguage(language: string): FormatLocale | null {
	const normalized = language.replace(/_/g, '-').toLowerCase();
	const [primary, region = ''] = normalized.split('-', 2);
	if (primary === 'zh') {
		return region === 'tw' || region === 'hk' || region === 'mo' || normalized.includes('hant')
			? 'zh-TW'
			: 'zh-CN';
	}
	if (primary === 'en') {
		return EN_GB_REGIONS.has(region) ? 'en-GB' : 'en-US';
	}
	return null;
}

export function browserFormatLocale(
	languages: readonly string[] = browserLanguages(),
	fallback: FormatLocale = 'en-US'
): FormatLocale {
	for (const language of languages) {
		const locale = formatLocaleFromLanguage(language);
		if (locale) return locale;
	}
	return fallback;
}

export function uiFallbackFormatLocale(uiLocale: string): FormatLocale {
	return uiLocale === 'zh' ? 'zh-CN' : 'en-US';
}

export function resolveFormatLocale(
	preference: FormatLocalePreference,
	fallback: FormatLocale,
	_languages: readonly string[] = browserLanguages()
): FormatLocale {
	if (preference !== AUTO && isFormatLocale(preference)) return preference;
	// The header language is the explicit UI override. `auto` follows it, so a
	// Chinese header does not silently render English month and weekday names.
	return fallback;
}

export function resolveTimeZone(preference: string, fallback: string): string {
	if (preference === AUTO) return isTimeZone(fallback) && fallback !== AUTO ? fallback : 'UTC';
	return isTimeZone(preference) ? preference : isTimeZone(fallback) && fallback !== AUTO ? fallback : 'UTC';
}

export function resolveDisplay(
	settings: DisplaySettings,
	overrides: DisplayOverrides,
	fallbackLocale: FormatLocale,
	browserZone: string,
	languages: readonly string[] = browserLanguages()
): ResolvedDisplay {
	return {
		timeZone: resolveTimeZone(overrides.time_zone ?? settings.time_zone, browserZone),
		formatLocale: resolveFormatLocale(
			overrides.format_locale ?? settings.format_locale,
			fallbackLocale,
			languages
		),
		dateFormat: overrides.date_format ?? settings.date_format,
		timeFormat: overrides.time_format ?? settings.time_format
	};
}

export function formatValidationError(error: string | undefined): string {
	switch (error) {
		case 'empty':
			return 'Pattern is required.';
		case 'too_long':
			return 'Pattern is too long.';
		case 'control_character':
			return 'Pattern contains unsupported characters.';
		case 'date_token':
			return 'This time pattern contains a date token.';
		case 'time_token':
			return 'This date pattern contains a time token.';
		case 'missing_token':
			return 'Pattern needs at least one token.';
		default:
			return 'Pattern is invalid.';
	}
}

export { DATE_PRESETS, TIME_PRESETS };
