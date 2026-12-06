import { locales, type Locale } from '#lib/paraglide/runtime.js';

export interface Language {
	code: Locale;
	nativeName: string;
	messageKey: `hm1.language.name.${Locale}`;
	localizedNames: Record<Locale, string>;
}

export const languageTable: readonly Language[] = [
	{
		code: 'en',
		nativeName: 'English',
		messageKey: 'hm1.language.name.en',
		localizedNames: { en: 'English', zh: '英语' }
	},
	{
		code: 'zh',
		nativeName: '简体中文',
		messageKey: 'hm1.language.name.zh',
		localizedNames: { en: 'Simplified Chinese', zh: '简体中文' }
	}
];

export function browserLocale(navigatorLanguages: readonly string[]): Locale {
	for (const language of navigatorLanguages) {
		const primary = language.trim().split(/[-_]/, 1)[0].toLowerCase();
		if (locales.includes(primary as Locale)) return primary as Locale;
	}
	return 'en';
}

/** Languages offered in the UI, restricted to the compiled Paraglide locales. */
export function supportedLanguages(): Language[] {
	return languageTable.filter((language) => locales.includes(language.code));
}
