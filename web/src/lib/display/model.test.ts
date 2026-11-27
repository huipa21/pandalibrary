import { describe, expect, it } from 'vitest';
import {
	AUTO,
	DEFAULT_DISPLAY_SETTINGS,
	browserFormatLocale,
	formatLocaleFromLanguage,
	formatValidationError,
	isDisplayOverrides,
	isDisplaySettings,
	isFormatLocale,
	isTimeZone,
	normalizeDisplaySettings,
	parseDisplayOverrides,
	parseDisplaySettings,
	resolveDisplay,
	resolveFormatLocale,
	resolveTimeZone
} from './model.js';

describe('display settings validation', () => {
	it('accepts the default settings and supported zones/locales', () => {
		expect(isDisplaySettings(DEFAULT_DISPLAY_SETTINGS)).toBe(true);
		expect(isTimeZone(AUTO)).toBe(true);
		expect(isTimeZone('UTC')).toBe(true);
		expect(isTimeZone('Asia/Shanghai')).toBe(true);
		expect(isTimeZone('Local')).toBe(false);
		expect(isTimeZone('')).toBe(false);
		expect(isTimeZone(' UTC')).toBe(false);
		expect(isFormatLocale('en-GB')).toBe(true);
		expect(isFormatLocale('zh-CN')).toBe(true);
		expect(isFormatLocale('fr-FR')).toBe(false);
	});

	it('rejects malformed settings and falls back to defaults', () => {
		expect(isDisplaySettings(null)).toBe(false);
		expect(isDisplaySettings({ ...DEFAULT_DISPLAY_SETTINGS, version: 2 })).toBe(false);
		expect(isDisplaySettings({ ...DEFAULT_DISPLAY_SETTINGS, time_zone: 'Mars/Base' })).toBe(false);
		expect(isDisplaySettings({ ...DEFAULT_DISPLAY_SETTINGS, format_locale: 'fr-FR' })).toBe(false);
		expect(isDisplaySettings({
			...DEFAULT_DISPLAY_SETTINGS,
			date_format: { kind: 'custom', pattern: 'h:mm' }
		})).toBe(false);
		expect(normalizeDisplaySettings({ broken: true })).toBe(DEFAULT_DISPLAY_SETTINGS);
		expect(parseDisplaySettings(DEFAULT_DISPLAY_SETTINGS)).toBe(DEFAULT_DISPLAY_SETTINGS);
		expect(() => parseDisplaySettings({ broken: true })).toThrow('Invalid display settings response.');
	});

	it('accepts custom Excel patterns in the matching field', () => {
		expect(isDisplaySettings({
			...DEFAULT_DISPLAY_SETTINGS,
			date_format: { kind: 'custom', pattern: 'dd-mmm-yyyy' },
			time_format: { kind: 'custom', pattern: 'h:mm AM/PM' }
		})).toBe(true);
	});

	it('validates user overrides with inheritance fields', () => {
		expect(isDisplayOverrides({ version: 1 })).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			time_zone: null,
			format_locale: null,
			date_format: null,
			time_format: null
		})).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			time_zone: 'Europe/Berlin',
			format_locale: 'en-GB',
			date_format: { kind: 'preset', id: 'long' }
		})).toBe(true);
		expect(isDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBe(false);
		expect(isDisplayOverrides({ version: 1, format_locale: 'fr-FR' })).toBe(false);
		expect(isDisplayOverrides({ version: 1, date_format: { kind: 'custom', pattern: 'h:mm' } })).toBe(false);
		expect(isDisplayOverrides({ version: 1, time_format: { kind: 'custom', pattern: 'yyyy' } })).toBe(false);
		expect(isDisplayOverrides({ version: 2 })).toBe(false);
	});

	it('parses synced override rows and ignores invalid ones', () => {
		expect(parseDisplayOverrides({ version: 1, time_zone: 'UTC' })).toEqual({
			version: 1,
			time_zone: 'UTC',
			format_locale: undefined,
			date_format: undefined,
			time_format: undefined
		});
		expect(parseDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBeNull();
		expect(parseDisplayOverrides('nope')).toBeNull();
	});
});

describe('browser locale and time zone resolution', () => {
	it('maps browser languages to supported format locales', () => {
		expect(formatLocaleFromLanguage('en-GB')).toBe('en-GB');
		expect(formatLocaleFromLanguage('en-AU')).toBe('en-GB');
		expect(formatLocaleFromLanguage('en-US')).toBe('en-US');
		expect(formatLocaleFromLanguage('en')).toBe('en-US');
		expect(formatLocaleFromLanguage('zh-CN')).toBe('zh-CN');
		expect(formatLocaleFromLanguage('zh-HK')).toBe('zh-TW');
		expect(formatLocaleFromLanguage('zh-Hant')).toBe('zh-TW');
		expect(formatLocaleFromLanguage('fr-FR')).toBeNull();
	});

	it('uses the first supported browser language and falls back to the UI locale', () => {
		expect(browserFormatLocale(['fr-FR', 'en-GB', 'zh-CN'], 'zh-TW')).toBe('en-GB');
		expect(browserFormatLocale(['fr-FR'], 'zh-TW')).toBe('zh-TW');
		expect(resolveFormatLocale(AUTO, 'zh-CN', ['en-GB'])).toBe('zh-CN');
		expect(resolveFormatLocale('en-US', 'zh-CN', ['en-GB'])).toBe('en-US');
	});

	it('resolves auto and invalid time zones to the browser zone', () => {
		expect(resolveTimeZone(AUTO, 'Asia/Shanghai')).toBe('Asia/Shanghai');
		expect(resolveTimeZone('Europe/Berlin', 'Asia/Shanghai')).toBe('Europe/Berlin');
		expect(resolveTimeZone('Mars/Base', 'Asia/Shanghai')).toBe('Asia/Shanghai');
		expect(resolveTimeZone('Mars/Base', 'Mars/Base')).toBe('UTC');
	});

	it('applies user overrides over site defaults and inherits nulls', () => {
		const settings = {
			...DEFAULT_DISPLAY_SETTINGS,
			time_zone: 'Europe/Berlin',
			format_locale: 'en-GB' as const,
			date_format: { kind: 'preset' as const, id: 'long' as const },
			time_format: { kind: 'preset' as const, id: '24h' as const }
		};
		expect(resolveDisplay(settings, { version: 1 }, 'en-US', 'Asia/Tokyo')).toEqual({
			timeZone: 'Europe/Berlin',
			formatLocale: 'en-GB',
			dateFormat: settings.date_format,
			timeFormat: settings.time_format
		});
		expect(resolveDisplay(settings, {
			version: 1,
			time_zone: AUTO,
			format_locale: AUTO,
			date_format: { kind: 'preset', id: 'short' },
			time_format: null
		}, 'zh-CN', 'Asia/Tokyo', ['fr-FR'])).toEqual({
			timeZone: 'Asia/Tokyo',
			formatLocale: 'zh-CN',
			dateFormat: { kind: 'preset', id: 'short' },
			timeFormat: settings.time_format
		});
	});
});

describe('validation messages', () => {
	it('maps every validation error to a readable message', () => {
		for (const error of ['empty', 'too_long', 'control_character', 'date_token', 'time_token', 'missing_token']) {
			expect(formatValidationError(error)).not.toBe('Pattern is invalid.');
		}
		expect(formatValidationError(undefined)).toBe('Pattern is invalid.');
	});
});
