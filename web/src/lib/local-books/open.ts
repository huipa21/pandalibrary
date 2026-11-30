import { sha256 } from '#lib/reader/hash.js';
import { localFileFor, rememberLocalFile } from './session.js';
import { getLocalBinding, saveLocalBinding, type LocalBookBinding } from './bindings.js';
import { lookupBookByHash, type BookByHashResponse, type BookMatchResult } from './api.js';

export interface OpenedLocalBook {
	readonly kind: 'opened';
	readonly sha256: string;
	readonly binding: LocalBookBinding;
	readonly response: BookByHashResponse;
	readonly route: string;
}

export interface LocalBookMatchRequest {
	readonly kind: 'match';
	readonly sha256: string;
	readonly filename: string;
	readonly query: string;
}

export type LocalOpenResult = OpenedLocalBook | LocalBookMatchRequest;

function defaultQuery(filename: string): string {
	return filename.replace(/\.[^.]+$/, '').replace(/[._]+/g, ' ').trim().slice(0, 256);
}

export function localReaderRoute(binding: Pick<LocalBookBinding, 'book_id' | 'book_file_id' | 'sha256'>, progress: BookByHashResponse['progress'] = null): string {
	const params = new URLSearchParams({ local: binding.sha256 });
	if (progress && Number.isFinite(progress.percentage)) {
		// The reader already restores server state, but this also covers a by-hash
		// response whose progress is newer than the cached /me state.
		params.set('fraction', String(progress.percentage));
	}
	return `/read/${binding.book_id}/${binding.book_file_id}?${params.toString()}`;
}

export async function bindLocalBook(
	userId: number, sha256: string, file: File, match: Pick<BookMatchResult, 'book_id' | 'format'> & { book_file_id: number },
	progress: BookByHashResponse['progress'] = null
): Promise<OpenedLocalBook> {
	const binding: LocalBookBinding = {
		user_id: userId,
		sha256,
		book_id: match.book_id,
		book_file_id: match.book_file_id,
		filename: file.name,
		format: match.format,
		last_opened_at: Date.now()
	};
	await saveLocalBinding(binding);
	rememberLocalFile(sha256, file);
	return {
		kind: 'opened',
		sha256,
		binding,
		response: {
			book_id: binding.book_id,
			book_file_id: binding.book_file_id,
			title: '',
			authors: [],
			format: binding.format,
			library_id: 0,
			cover_url: null,
			visibility_check_passed: true,
			progress
		},
		route: localReaderRoute(binding, progress)
	};
}

/** Hash a picked file and bind it to the visible library book with the same bytes. */
export async function resolveLocalFile(file: File, userId: number): Promise<LocalOpenResult> {
	const digest = await sha256(file);
	rememberLocalFile(digest, file);
	if (typeof navigator !== 'undefined' && !navigator.onLine) {
		const binding = await getLocalBinding(userId, digest);
		if (!binding) throw new Error('This local file has not been opened on this device before.');
		return {
			kind: 'opened', sha256: digest, binding,
			response: {
				book_id: binding.book_id, book_file_id: binding.book_file_id, title: '',
				authors: [], format: binding.format, library_id: 0, cover_url: null,
				visibility_check_passed: true, progress: null
			},
			route: localReaderRoute(binding)
		};
	}
	const response = await lookupBookByHash(digest);
	if (!response) {
		return { kind: 'match', sha256: digest, filename: file.name, query: defaultQuery(file.name) };
	}
	const binding: LocalBookBinding = {
		user_id: userId,
		sha256: digest,
		book_id: response.book_id,
		book_file_id: response.book_file_id,
		filename: file.name,
		format: response.format,
		last_opened_at: Date.now()
	};
	await saveLocalBinding(binding);
	return { kind: 'opened', sha256: digest, binding, response, route: localReaderRoute(binding, response.progress) };
}

export function hasPickedLocalFile(sha256: string | null): boolean {
	return localFileFor(sha256) !== null;
}
