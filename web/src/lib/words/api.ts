import { api, type JsonValue } from '#lib/api/client.js';
import type { Page } from '#lib/catalog/types.js';
import type { DictionaryEntry, DictionaryLanguage, DictionaryResult } from '#lib/dictionary/types.js';
import { requestErrorKind } from '#lib/paging/errors.js';

export type WordKind = 'word' | 'phrase';
export type WordStatus = 'ok' | 'no_result';
export type WordsErrorKey = 'bv4.words.error' | 'bv4.words.session' | 'bv4.words.connection';

export interface LookupSource {
	book_file_id: number | null;
	locator: unknown;
	fraction: number;
	chapter?: string;
}

export interface LookupEntry extends DictionaryEntry {
	last_seen_at: string;
}

export interface WordbookRef {
	id: number;
	name: string;
	archived: boolean;
}

export interface LookupWord {
	id: number;
	book_id: number;
	text: string;
	kind: WordKind;
	lookup_count: number;
	status: WordStatus;
	source: LookupSource;
	entries: LookupEntry[];
	wordbooks: WordbookRef[];
	first_looked_at: string;
	last_looked_at: string;
}

export interface WordPage extends Page<LookupWord> {
	total: number;
	max_words: number;
}

export interface BookLookupInput {
	text: string;
	kind: WordKind;
	from: DictionaryLanguage;
	to: DictionaryLanguage;
	source: LookupSource;
}

export interface BookLookupResponse {
	result: DictionaryResult;
	word: LookupWord | null;
	recorded: boolean;
	limit_reached: boolean;
}

/** Records a reader dictionary lookup and returns the same result the panel displays. */
export async function lookupBookWord(
	bookId: number,
	input: BookLookupInput,
	options: { signal?: AbortSignal } = {}
): Promise<BookLookupResponse> {
	return api.request<BookLookupResponse>(`/books/${bookId}/word-lookups`, {
		method: 'POST',
		body: input as unknown as JsonValue,
		signal: options.signal
	});
}

export async function listBookWords(
	bookId: number,
	cursor: string | null,
	query = '',
	signal?: AbortSignal
): Promise<WordPage> {
	const params = new URLSearchParams({ limit: '50' });
	if (cursor !== null) params.set('cursor', cursor);
	const search = query.trim();
	if (search) params.set('q', search);
	return api.request<WordPage>(`/books/${bookId}/words?${params.toString()}`, { signal });
}

/** Removes one lookup record; saved wordbook entries are intentionally left untouched. */
export async function deleteBookWord(bookId: number, wordId: number): Promise<void> {
	await api.request<undefined>(`/books/${bookId}/words/${wordId}`, { method: 'DELETE' });
}

export function wordsErrorKey(error: unknown): WordsErrorKey {
	switch (requestErrorKind(error)) {
		case 'unauthorized':
			return 'bv4.words.session';
		case 'connection':
			return 'bv4.words.connection';
		default:
			return 'bv4.words.error';
	}
}

export function lookupHref(word: Pick<LookupWord, 'book_id' | 'source'>): string | null {
	if (!Number.isSafeInteger(word.book_id) || word.book_id < 1) return null;
	const fileId = word.source.book_file_id;
	if (fileId === null || !Number.isSafeInteger(fileId) || fileId < 1) return null;
	const params = new URLSearchParams();
	if (word.source.locator !== undefined && word.source.locator !== null) {
		params.set('locator', JSON.stringify(word.source.locator));
	}
	if (Number.isFinite(word.source.fraction)) {
		params.set('fraction', String(Math.min(1, Math.max(0, word.source.fraction))));
	}
	const search = params.toString();
	return `/read/${word.book_id}/${fileId}${search ? `?${search}` : ''}`;
}
