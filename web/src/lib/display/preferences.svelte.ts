import { getLocale } from '#lib/paraglide/runtime.js';
import {
	DATE_PRESETS,
	TIME_PRESET_OPTIONS,
	formatDateOnly,
	formatDateTime,
	formatTimeOnly,
	type DateFormatSpec,
	type DateTimeFormatOptions,
	type TimeFormatSpec
} from './datetime.js';
import { fetchDisplaySettings } from './api.js';
import {
	AUTO,
	DEFAULT_DISPLAY_SETTINGS,
	DISPLAY_SETTINGS_KEY,
	browserTimeZone,
	isDisplayOverrides,
	normalizeDisplaySettings,
	parseDisplayOverrides,
	resolveDisplay,
	type DisplayOverrides,
	type DisplaySettings,
	type ResolvedDisplay
} from './model.js';

const CACHE_KEY = 'pandalibrary.display.defaults.v1';

function storage(): Storage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		return null;
	}
}

function readCache(): DisplaySettings {
	try {
		const raw = storage()?.getItem(CACHE_KEY);
		return raw ? normalizeDisplaySettings(JSON.parse(raw)) : DEFAULT_DISPLAY_SETTINGS;
	} catch {
		return DEFAULT_DISPLAY_SETTINGS;
	}
}

function writeCache(settings: DisplaySettings): void {
	try {
		storage()?.setItem(CACHE_KEY, JSON.stringify(settings));
	} catch {
		// A full or blocked storage area must not break rendering.
	}
}

let settings = $state<DisplaySettings>(readCache());
let overrides = $state<DisplayOverrides>({ version: 1 });
let browserZone = $state(browserTimeZone());
let uiLocale = $state<string>(getLocale());
let loaded = $state(false);
let loadError = $state('');
let loadPromise: Promise<void> | null = null;

function effective(): ResolvedDisplay {
	return resolveDisplay(settings, overrides, browserZone);
}

/** Re-resolves browser time zone and the active UI language after navigation or a locale change. */
export function refreshDisplayContext(): void {
	browserZone = browserTimeZone();
	uiLocale = getLocale();
}

/** Loads global defaults once. Cached defaults render immediately and survive an offline request. */
export function loadDisplaySettings(force = false): Promise<void> {
	if (loaded && !force) return Promise.resolve();
	if (loadPromise && !force) return loadPromise;
	loadPromise = (async () => {
		loadError = '';
		try {
			const fetched = await fetchDisplaySettings();
			settings = fetched;
			writeCache(fetched);
		} catch (error) {
			console.error('Could not load display settings', error);
			loadError = error instanceof Error ? error.message : String(error);
			settings = readCache();
		} finally {
			loaded = true;
			loadPromise = null;
		}
	})();
	return loadPromise;
}

export function setDisplaySettings(next: DisplaySettings): void {
	settings = normalizeDisplaySettings(next);
	writeCache(settings);
	loaded = true;
	loadError = '';
}

export function setDisplayOverrides(next: DisplayOverrides): void {
	overrides = isDisplayOverrides(next) ? next : { version: 1 };
}

export function clearDisplayOverrides(): void {
	overrides = { version: 1 };
}

/** Reads the synced `display.preferences.v1` row, if present. */
export function loadDisplayOverrides(rows: readonly { readonly key: string; readonly value: unknown }[]): void {
	const row = rows.find((item) => item.key === DISPLAY_SETTINGS_KEY);
	if (!row) {
		clearDisplayOverrides();
		return;
	}
	const parsed = parseDisplayOverrides(row.value);
	overrides = parsed ?? { version: 1 };
}

export function displayOverridesPayload(): DisplayOverrides {
	return overrides;
}

function safe(value: Date | string | number | null | undefined, format: () => string): string {
	if (value === null || value === undefined || value === '') return '';
	try {
		return format();
	} catch {
		return typeof value === 'string' ? value : '';
	}
}

/** Formats a full timestamp with the effective site/user policy. Invalid input degrades to its raw text. */
export function formatDisplayDateTime(
	value: Date | string | number | null | undefined,
	options: DateTimeFormatOptions = {}
): string {
	return safe(value, () => {
		const current = effective();
		return formatDateTime(value as Date | string | number, {
			locale: uiLocale,
			timeZone: current.timeZone,
			date: current.dateFormat,
			time: current.timeFormat,
			...options
		});
	});
}

/** Formats a calendar date, preserving date-only semantics. */
export function formatDisplayDate(
	value: Date | string | number | null | undefined,
	options: DateTimeFormatOptions = {}
): string {
	return safe(value, () => {
		const current = effective();
		return formatDateOnly(value as Date | string | number, {
			locale: uiLocale,
			timeZone: current.timeZone,
			date: current.dateFormat,
			...options
		});
	});
}

/** Formats a clock time using the effective time format. */
export function formatDisplayTime(
	value: Date | string | number | null | undefined,
	options: DateTimeFormatOptions = {}
): string {
	return safe(value, () => {
		const current = effective();
		return formatTimeOnly(value as Date | string | number, {
			locale: uiLocale,
			timeZone: current.timeZone,
			time: current.timeFormat,
			...options
		});
	});
}

/** Compatibility alias used by existing admin timestamp call sites. */
export function formatTimestamp(value: string | null | undefined): string {
	return formatDisplayDateTime(value);
}

export interface DisplayPreview {
	readonly locale: string;
	readonly timeZone: string;
	readonly date: DateFormatSpec;
	readonly time: TimeFormatSpec;
}

export function previewDisplay(options: Partial<DisplayPreview> = {}): {
	dateTime: string;
	date: string;
	time: string;
} {
	const current = effective();
	const locale = options.locale ?? uiLocale;
	const timeZone = options.timeZone ?? current.timeZone;
	const date = options.date ?? current.dateFormat;
	const time = options.time ?? current.timeFormat;
	const sample = '2026-11-21T11:06:45Z';
	return {
		dateTime: formatDateTime(sample, { locale, timeZone, date, time }),
		date: formatDateOnly(sample, { locale, timeZone, date }),
		time: formatTimeOnly(sample, { locale, timeZone, time })
	};
}

export function displayDatePresets(): readonly DateFormatSpec[] {
	return DATE_PRESETS.map((id) => ({ kind: 'preset' as const, id }));
}

export function displayTimePresets(): readonly TimeFormatSpec[] {
	return TIME_PRESET_OPTIONS.map((id) => ({ kind: 'preset' as const, id }));
}

export const displayPreferences = {
	get settings(): DisplaySettings {
		return settings;
	},
	get overrides(): DisplayOverrides {
		return overrides;
	},
	get loaded(): boolean {
		return loaded;
	},
	get error(): string {
		return loadError;
	},
	get resolved(): ResolvedDisplay {
		return effective();
	},
	get timeZone(): string {
		return effective().timeZone;
	},
	get dateFormat(): DateFormatSpec {
		return effective().dateFormat;
	},
	get timeFormat(): TimeFormatSpec {
		return effective().timeFormat;
	},
	get usingBrowserTimeZone(): boolean {
		return (overrides.time_zone ?? settings.time_zone) === AUTO;
	}
};
