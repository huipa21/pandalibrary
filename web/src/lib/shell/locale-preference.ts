import type { Locale } from '#lib/paraglide/runtime.js';
import { browserLocale } from './languages.js';

/** Whether the UI follows the device/browser language or the account preference. */
export type LanguageMode = 'system' | 'account';

export const LANGUAGE_MODE_KEY = 'pandalibrary.language-mode';
export const LOCAL_ONLY_KEY = 'pandalibrary.language-local-only';
export const LOCAL_ONLY_NOTICE_KEY = 'pandalibrary.language-local-only-notice';

interface LanguageStorage {
	getItem(key: string): string | null;
	setItem(key: string, value: string): void;
}

/**
 * Reads the persisted mode. Devices without a choice default to the system
 * language so a stale account or cookie cannot pin the UI to another locale.
 */
export function readLanguageMode(storage: LanguageStorage): LanguageMode {
	try {
		const stored = storage.getItem(LANGUAGE_MODE_KEY);
		if (stored === 'system' || stored === 'account') return stored;
		// A legacy local-only override is an explicit device choice.
		if (storage.getItem(LOCAL_ONLY_KEY) === '1') return 'account';
	} catch (error) {
		console.error('Could not read the language mode', error);
	}
	return 'system';
}

export function writeLanguageMode(storage: LanguageStorage, mode: LanguageMode): void {
	try {
		storage.setItem(LANGUAGE_MODE_KEY, mode);
	} catch (error) {
		console.error('Could not save the language mode', error);
	}
}

export function resolveLanguage(
	mode: LanguageMode,
	accountLocale: Locale,
	navigatorLanguages: readonly string[]
): Locale {
	return mode === 'system' ? browserLocale(navigatorLanguages) : accountLocale;
}
