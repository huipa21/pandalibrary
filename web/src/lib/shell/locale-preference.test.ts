import { describe, expect, it } from 'vitest';
import {
	LANGUAGE_MODE_KEY,
	LOCAL_ONLY_KEY,
	readLanguageMode,
	resolveLanguage,
	writeLanguageMode
} from './locale-preference.js';

function storage(values: Record<string, string> = {}) {
	return {
		getItem: (key: string) => values[key] ?? null,
		setItem: (key: string, value: string) => {
			values[key] = value;
		}
	};
}

describe('readLanguageMode', () => {
	it('follows the system language when no choice is stored', () => {
		expect(readLanguageMode(storage())).toBe('system');
	});

	it('keeps an explicit account language choice', () => {
		expect(readLanguageMode(storage({ [LANGUAGE_MODE_KEY]: 'account' }))).toBe('account');
	});

	it('treats a legacy local-only override as an account choice', () => {
		expect(readLanguageMode(storage({ [LOCAL_ONLY_KEY]: '1' }))).toBe('account');
	});

	it('ignores unknown values', () => {
		expect(readLanguageMode(storage({ [LANGUAGE_MODE_KEY]: 'fr' }))).toBe('system');
	});
});

describe('writeLanguageMode', () => {
	it('persists the selected mode', () => {
		const values: Record<string, string> = {};
		writeLanguageMode(storage(values), 'account');
		expect(values[LANGUAGE_MODE_KEY]).toBe('account');
	});
});

describe('resolveLanguage', () => {
	it('uses the browser language in system mode', () => {
		expect(resolveLanguage('system', 'en', ['zh-CN', 'en'])).toBe('zh');
	});

	it('uses the account language in account mode', () => {
		expect(resolveLanguage('account', 'zh', ['en-US'])).toBe('zh');
	});

	it('falls back to English for unsupported browser languages', () => {
		expect(resolveLanguage('system', 'zh', ['fr-FR'])).toBe('en');
	});
});
