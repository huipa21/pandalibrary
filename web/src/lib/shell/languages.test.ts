import { describe, expect, it } from 'vitest';
import { browserLocale, supportedLanguages } from './languages.js';

describe('browserLocale', () => {
	it('matches the first supported browser language, ignoring region suffixes', () => {
		expect(browserLocale(['fr-FR', 'zh-CN', 'en'])).toBe('zh');
		expect(browserLocale(['en-US', 'zh-CN'])).toBe('en');
	});

	it('falls back to English for unsupported browser languages', () => {
		expect(browserLocale(['fr', 'de-DE'])).toBe('en');
	});
});

describe('supportedLanguages', () => {
	it('lists every compiled locale', () => {
		expect(supportedLanguages().map(({ code }) => code)).toEqual(['en', 'zh']);
	});
});
