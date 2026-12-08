import { describe, expect, it } from 'vitest';
import {
	AUTO,
	editableTimeZone,
	formatValidationError,
	isDisplayOverrides,
	isTimeZone,
	parseDisplayOverrides,
	resolveDisplay,
	resolveTimeZone
} from './model.js';

describe('display overrides validation', () => {
	it('accepts auto and supported time zones', () => {
		expect(isTimeZone(AUTO)).toBe(true);
		expect(isTimeZone('UTC')).toBe(true);
		expect(isTimeZone('Asia/Shanghai')).toBe(true);
		expect(isTimeZone('Local')).toBe(false);
		expect(isTimeZone('')).toBe(false);
		expect(isTimeZone(' UTC')).toBe(false);
	});

	it('accepts empty, null and explicitly set overrides', () => {
		expect(isDisplayOverrides({ version: 1 })).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			time_zone: null,
			date_format: null,
			time_format: null
		})).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			time_zone: AUTO,
			date_format: { kind: 'preset', id: 'auto' },
			time_format: { kind: 'preset', id: '24h' }
		})).toBe(true);
		expect(isDisplayOverrides({
			version: 1,
			date_format: { kind: 'custom', pattern: 'dd-mmm-yyyy' },
			time_format: { kind: 'custom', pattern: 'h:mm AM/PM' }
		})).toBe(true);
	});

	it('rejects malformed overrides', () => {
		expect(isDisplayOverrides(null)).toBe(false);
		expect(isDisplayOverrides({ version: 2 })).toBe(false);
		expect(isDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBe(false);
		expect(isDisplayOverrides({ version: 1, date_format: { kind: 'preset', id: 'nope' } })).toBe(false);
		expect(isDisplayOverrides({ version: 1, date_format: { kind: 'custom', pattern: 'h:mm' } })).toBe(false);
		expect(isDisplayOverrides({ version: 1, time_format: { kind: 'custom', pattern: 'yyyy' } })).toBe(false);
	});

	it('parses synced override rows and ignores invalid ones', () => {
		expect(parseDisplayOverrides({ version: 1, time_zone: 'UTC' })).toEqual({
			version: 1,
			time_zone: 'UTC',
			date_format: undefined,
			time_format: undefined
		});
		expect(parseDisplayOverrides({ version: 1, time_zone: 'Mars/Base' })).toBeNull();
		expect(parseDisplayOverrides({ version: 2 })).toBeNull();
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

	it('falls back to automatic defaults for missing and null overrides', () => {
		const automatic = {
			timeZone: 'Asia/Shanghai',
			dateFormat: { kind: 'preset' as const, id: 'auto' as const },
			timeFormat: { kind: 'preset' as const, id: 'auto' as const }
		};
		expect(resolveDisplay({ version: 1 }, 'Asia/Shanghai')).toEqual(automatic);
		expect(resolveDisplay({
			version: 1,
			time_zone: null,
			date_format: null,
			time_format: null
		}, 'Asia/Shanghai')).toEqual(automatic);
		expect(resolveDisplay({
			version: 1,
			time_zone: AUTO,
			date_format: null,
			time_format: null
		}, 'Asia/Shanghai')).toEqual(automatic);
		expect(resolveDisplay({ version: 1 }, 'Mars/Base').timeZone).toBe('UTC');
	});

	it('prefers explicit overrides over automatic defaults', () => {
		expect(resolveDisplay({
			version: 1,
			time_zone: 'Europe/Berlin',
			date_format: { kind: 'preset', id: 'long' },
			time_format: { kind: 'custom', pattern: 'HH:mm' }
		}, 'Asia/Tokyo')).toEqual({
			timeZone: 'Europe/Berlin',
			dateFormat: { kind: 'preset', id: 'long' },
			timeFormat: { kind: 'custom', pattern: 'HH:mm' }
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
