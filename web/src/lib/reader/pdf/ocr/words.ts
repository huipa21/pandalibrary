import type { OcrWord } from './types.js';

const CJK = /[\p{Script=Han}\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Hangul}]/u;

/** Joins OCR words without inserting spaces between adjacent CJK characters. */
export function joinOcrWords(words: Pick<OcrWord, 'text'>[]): string {
	return words.map((word) => word.text.trim()).filter(Boolean).reduce((text, word) => {
		if (!text) return word;
		const last = Array.from(text).at(-1)!;
		return text + (CJK.test(last) && CJK.test(Array.from(word)[0]) ? '' : ' ') + word;
	}, '');
}
