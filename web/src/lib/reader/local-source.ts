import { BlobSource, type ReaderSource } from './source.js';
import type { ReaderCacheBookMeta } from './range-cache.js';

/**
 * Adapts a user-picked local File to the reader's ReaderSource contract.
 * No network is involved; range reads slice the local Blob directly.
 */
export function makeLocalSource(file: File, bookMeta?: ReaderCacheBookMeta): ReaderSource {
	const source = new BlobSource(file, {
		original_filename: file.name,
		format: file.name.split('.').pop()?.toLowerCase() ?? ''
	}, bookMeta);
	return source;
}
