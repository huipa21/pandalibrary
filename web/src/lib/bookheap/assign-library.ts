import type { Library } from '#lib/admin/types.js';

/** Remembers the last library used by the Bookheap assign dialog across reloads. */
export const ASSIGN_LIBRARY_STORAGE_KEY = 'pandalibrary.bookheap.assign.library';

function positiveId(value: unknown): number | null {
	const id = typeof value === 'number' ? value : Number(value);
	return Number.isSafeInteger(id) && id > 0 ? id : null;
}

function storage(): Storage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		return null;
	}
}

export function readLastAssignLibraryId(): number | null {
	try {
		return positiveId(storage()?.getItem(ASSIGN_LIBRARY_STORAGE_KEY));
	} catch {
		return null;
	}
}

export function rememberLastAssignLibraryId(id: number | null): void {
	try {
		const value = positiveId(id);
		if (value === null) storage()?.removeItem(ASSIGN_LIBRARY_STORAGE_KEY);
		else storage()?.setItem(ASSIGN_LIBRARY_STORAGE_KEY, String(value));
	} catch {
		// Restricted storage must not block assignments.
	}
}

/**
 * Prefers the only available library, then the current in-dialog choice, then
 * the last library used by the assign dialog.
 */
export function resolveAssignLibraryId(
	libraries: readonly Pick<Library, 'id'>[],
	current: number | null,
	stored: number | null = readLastAssignLibraryId()
): number | null {
	if (libraries.length === 1) return libraries[0]?.id ?? null;
	const valid = (id: number | null) => id !== null && libraries.some((library) => library.id === id) ? id : null;
	return valid(current) ?? valid(stored);
}
