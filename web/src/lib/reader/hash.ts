/**
 * Returns the lowercase SHA-256 digest of a browser Blob or File.
 *
 * This buffers the whole file because the server identity is the full-file hash;
 * a 500 MB scanned PDF therefore needs a transient 500 MB ArrayBuffer. That is an
 * accepted desktop tradeoff; partial hashing would not match `book_files.sha256`.
 */
export async function sha256(file: Blob): Promise<string> {
	const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer());
	return Array.from(new Uint8Array(digest), (byte) => byte.toString(16).padStart(2, '0')).join('');
}
