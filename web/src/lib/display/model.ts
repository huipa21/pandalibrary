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

export interface DisplaySettings {
	readonly version: 1;
	readonly time_zone: string;
	readonly date_format: DateFormatSpec;
	readonly time_format: TimeFormatSpec;
}

export interface DisplayOverrides {
	readonly version: 1;
	readonly time_zone?: string | null;
	readonly date_format?: DateFormatSpec | null;
	readonly time_format?: TimeFormatSpec | null;
}

export interface ResolvedDisplay {
	readonly timeZone: string;
	readonly dateFormat: DateFormatSpec;
	readonly timeFormat: TimeFormatSpec;
}

export const DEFAULT_DISPLAY_SETTINGS: DisplaySettings = {
	version: 1,
	time_zone: AUTO,
	date_format: { kind: 'preset', id: 'iso' },
	time_format: { kind: 'preset', id: '24h_seconds' }
};

export function isRecord(value: unknown): value is Record<string, unknown> {
	return typeof value === 'object' && value !== null && !Array.isArray(value);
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
	return isTimeZone(value.time_zone) && isDateFormat(value.date_format) && isTimeFormat(value.time_format);
}

export function isDisplayOverrides(value: unknown): value is DisplayOverrides {
	if (!isRecord(value) || value.version !== 1) return false;
	const field = (key: string): unknown => value[key];
	if (field('time_zone') !== undefined && field('time_zone') !== null && !isTimeZone(field('time_zone'))) {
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
		date_format: value.date_format === undefined ? undefined : (value.date_format as DateFormatSpec | null),
		time_format: value.time_format === undefined ? undefined : (value.time_format as TimeFormatSpec | null)
	};
	return isDisplayOverrides(candidate) ? candidate : null;
}

export function browserTimeZone(): string {
	try {
		const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
		if (isTimeZone(zone) && zone !== AUTO) return zone;
	} catch {
		// Fall through to the stable regional default.
	}
	return isTimeZone('Asia/Shanghai') ? 'Asia/Shanghai' : 'UTC';
}

/** Converts an inherited/legacy `auto` zone into the browser's concrete IANA zone. */
export function editableTimeZone(preference: string | null | undefined): string {
	if (!preference || preference === AUTO || !isTimeZone(preference)) return browserTimeZone();
	return preference;
}

export function resolveTimeZone(preference: string, fallback: string): string {
	if (preference === AUTO) return isTimeZone(fallback) && fallback !== AUTO ? fallback : 'UTC';
	return isTimeZone(preference) ? preference : isTimeZone(fallback) && fallback !== AUTO ? fallback : 'UTC';
}

export function resolveDisplay(
	settings: DisplaySettings,
	overrides: DisplayOverrides,
	browserZone: string
): ResolvedDisplay {
	return {
		timeZone: resolveTimeZone(overrides.time_zone ?? settings.time_zone, browserZone),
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
