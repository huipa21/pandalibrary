import { getLocale } from '#lib/paraglide/runtime.js';
import {
	formatDateOnly,
	formatDateTime,
	formatTimeOnly,
	type DateFormatSpec,
	type DateTimeFormatOptions,
	type TimeFormatSpec
} from './datetime.js';
import {
	AUTO,
	DISPLAY_SETTINGS_KEY,
	browserTimeZone,
	isDisplayOverrides,
	parseDisplayOverrides,
	resolveDisplay,
	type DisplayOverrides,
	type ResolvedDisplay
} from './model.js';

let overrides = $state<DisplayOverrides>({ version: 1 });
let browserZone = $state(browserTimeZone());
let uiLocale = $state<string>(getLocale());

function effective(): ResolvedDisplay {
	return resolveDisplay(overrides, browserZone);
}

/** Re-resolves browser time zone and the active UI language after navigation or a locale change. */
export function refreshDisplayContext(): void {
	browserZone = browserTimeZone();
	uiLocale = getLocale();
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

function safe(value: Date | string | number | null | undefined, format: () => string): string {
	if (value === null || value === undefined || value === '') return '';
	try {
		return format();
	} catch {
		return typeof value === 'string' ? value : '';
	}
}

/** Formats a full timestamp with the effective user policy. Invalid input degrades to its raw text. */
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
	const sample = '2016-11-27T16:40:25Z';
	return {
		dateTime: formatDateTime(sample, { locale, timeZone, date, time }),
		date: formatDateOnly(sample, { locale, timeZone, date }),
		time: formatTimeOnly(sample, { locale, timeZone, time })
	};
}

export const displayPreferences = {
	get overrides(): DisplayOverrides {
		return overrides;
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
		return (overrides.time_zone ?? AUTO) === AUTO;
	}
};
