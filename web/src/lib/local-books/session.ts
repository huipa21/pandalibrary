/**
 * The picked File lives only for this browser session. Bindings deliberately store
 * no book bytes; a page reload requires the user to pick the file again.
 */
const pickedFiles = new Map<string, File>();

export function rememberLocalFile(sha256: string, file: File): void {
	pickedFiles.set(sha256, file);
}

export function localFileFor(sha256: string | null | undefined): File | null {
	return sha256 ? pickedFiles.get(sha256) ?? null : null;
}

export function forgetLocalFile(sha256: string): void {
	pickedFiles.delete(sha256);
}
