import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	ASSIGN_LIBRARY_STORAGE_KEY,
	readLastAssignLibraryId,
	rememberLastAssignLibraryId,
	resolveAssignLibraryId
} from './assign-library.js';

const libraries = [{ id: 2 }, { id: 3 }];

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('assign library defaulting', () => {
	it('selects the only library regardless of the current or stored choice', () => {
		expect(resolveAssignLibraryId([{ id: 7 }], 2, 3)).toBe(7);
		expect(resolveAssignLibraryId([{ id: 7 }], null, null)).toBe(7);
		expect(resolveAssignLibraryId([], 2, 3)).toBeNull();
	});

	it('keeps a valid current choice before the stored choice', () => {
		expect(resolveAssignLibraryId(libraries, 3, 2)).toBe(3);
		expect(resolveAssignLibraryId(libraries, null, 2)).toBe(2);
	});

	it('falls back to the last assigned library when there is no current choice', () => {
		expect(resolveAssignLibraryId(libraries, null, 2)).toBe(2);
		expect(resolveAssignLibraryId(libraries, null, null)).toBeNull();
	});

	it('ignores choices that are no longer available', () => {
		expect(resolveAssignLibraryId(libraries, 9, 3)).toBe(3);
		expect(resolveAssignLibraryId(libraries, 8, 9)).toBeNull();
	});

	it('reads and writes the last assigned library safely', () => {
		const values = new Map<string, string>();
		vi.stubGlobal('localStorage', {
			getItem: (key: string) => values.get(key) ?? null,
			setItem: (key: string, value: string) => values.set(key, value),
			removeItem: (key: string) => values.delete(key)
		});
		expect(readLastAssignLibraryId()).toBeNull();
		rememberLastAssignLibraryId(4);
		expect(values.get(ASSIGN_LIBRARY_STORAGE_KEY)).toBe('4');
		expect(readLastAssignLibraryId()).toBe(4);
		rememberLastAssignLibraryId(0);
		expect(values.has(ASSIGN_LIBRARY_STORAGE_KEY)).toBe(false);
		vi.stubGlobal('localStorage', {
			getItem() { throw new Error('SecurityError'); },
			setItem() { throw new Error('QuotaExceededError'); },
			removeItem() { throw new Error('SecurityError'); }
		});
		expect(readLastAssignLibraryId()).toBeNull();
		expect(() => rememberLastAssignLibraryId(4)).not.toThrow();
		expect(() => rememberLastAssignLibraryId(null)).not.toThrow();
	});
});
