import { describe, expect, it } from 'vitest';
import { timeZoneLabel, timeZoneOffset, timeZoneOptions } from './timezone.js';

describe('time zone labels', () => {
	it('shows signed whole and fractional offsets', () => {
		const winter = new Date('2026-01-15T12:00:00Z');
		expect(timeZoneOffset('Asia/Shanghai', winter)).toBe('+8');
		expect(timeZoneOffset('UTC', winter)).toBe('+0');
		expect(timeZoneOffset('America/New_York', winter)).toBe('-5');
		expect(timeZoneOffset('Asia/Kathmandu', winter)).toBe('+5:45');
		expect(timeZoneLabel('Asia/Shanghai', winter)).toBe('Asia/Shanghai +8');
	});

	it('keeps the browser zone first and de-duplicates it', () => {
		const options = timeZoneOptions('Europe/Berlin', 'Asia/Shanghai');
		expect(options[0]).toBe('Asia/Shanghai');
		expect(options.filter((zone) => zone === 'Asia/Shanghai')).toHaveLength(1);
		expect(options).toContain('Europe/Berlin');
		expect(options).toContain('UTC');
	});
});
