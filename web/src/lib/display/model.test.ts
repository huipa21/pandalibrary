import { describe, expect, it } from 'vitest';
import {
	AUTO,
	DEFAULT_DISPLAY_SETTINGS,
	editableTimeZone,
	formatValidationError,
	isDisplayOverrides,
	isDisplaySettings,
	isTimeZone,
	normalizeDisplaySettings,
	parseDisplayOverrides,
	parseDisplaySettings,
	resolveDisplay,
	resolveTimeZone
} from './model.js';

describe('display settings validation', () => {
	it('accepts the default settings and supported zones', () => {
		expect(isDisplaySettings(DEFAULT_DISPLAY_SETTINGS)).toBe(true);
		expect(isTimeZone(AUTO)).toBe(true);
		expect(isTimeZone('UTC')).toBe(true);
		expect(isTimeZone('Asia/Shanghai')).toBe(true);
		expect(isTimeZone('Local')).toBe(false);
		expect(isTimeZone('')).toBe(false);
		expect(isTimeZone(' UTC')).toBe(false);
	});

	it('rejects malformed settings and falls back to defaults', () => {
		expect(isDisplaySettings(null)).toBe(false);
		expect(isDisplaySettings({ ...DEFAULT_DISPLAY_SETTINGS, version: 2 })).toBe(false);
		expect(isDisplaySettings({ ...DEFAULT_DISPLAY_SETTINGS, time_zone: 'Mars/Base' })).toBe(false);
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
			date_format: null,
			time_format: null
		})).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			time_zone: 'Europe/Berlin',
			date_format: { kind: 'preset', id: 'long' }
		})).toBe(true);
		expect(isDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBe(false);
		expect(isDisplayOverrides({ version: 1, date_format: { kind: 'custom', pattern: 'h:mm' } })).toBe(false);
		expect(isDisplayOverrides({ version: 1, time_format: { kind: 'custom', pattern: 'yyyy' } })).toBe(false);
		expect(isDisplayOverrides({ version: 2 })).toBe(false);
	});

	it('parses synced override rows and ignores invalid ones', () => {
		expect(parseDisplayOverrides({ version: 1, time_zone: 'UTC' })).toEqual({
			version: 1,
			time_zone: 'UTC',
			date_format: undefined,
			time_format: undefined
		});
		expect(parseDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBeNull();
		expect(parseDisplayOverrides('nope')).toBeNull();
	});
});

describe('time zone and display resolution', () => {
	it('resolves auto and invalid time zones to the browser zone', () => {
		expect(resolveTimeZone(AUTO, 'Asia/Shanghai')).toBe('Asia/Shanghai');
		expect(resolveTimeZone('Europe/Berlin', 'Asia/Shanghai')).toBe('Europe/Berlin');
		expect(resolveTimeZone('Mars/Base', 'Asia/Shanghai')).toBe('Asia/Shanghai');
		expect(resolveTimeZone('Mars/Base', 'Mars/Base')).toBe('UTC');
	});

	it('turns auto into a concrete editable zone', () => {
		expect(editableTimeZone(AUTO)).toBe(resolveTimeZone(AUTO, editableTimeZone(AUTO)));
		expect(editableTimeZone('Europe/Berlin')).toBe('Europe/Berlin');
		expect(editableTimeZone(null)).toBe(resolveTimeZone(AUTO, editableTimeZone(null)));
	});

	it('applies user overrides over site defaults and inherits nulls', () => {
		const settings = {
			...DEFAULT_DISPLAY_SETTINGS,
			time_zone: 'Europe/Berlin',
			date_format: { kind: 'preset' as const, id: 'long' as const },
			time_format: { kind: 'preset' as const, id: '24h' as const }
		};
		expect(resolveDisplay(settings, { version: 1 }, 'Asia/Tokyo')).toEqual({
			timeZone: 'Europe/Berlin',
			dateFormat: settings.date_format,
			timeFormat: settings.time_format
		});
		expect(resolveDisplay(settings, {
			version: 1,
			time_zone: AUTO,
			date_format: { kind: 'preset', id: 'short' },
			time_format: null
		}, 'Asia/Tokyo')).toEqual({
			timeZone: 'Asia/Tokyo',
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
