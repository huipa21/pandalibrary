import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { initializeViewMode, setViewMode, viewMode } from './view-mode.svelte.js';

const STORAGE_KEY = 'pandalibrary.view';
const LEGACY_KEY = 'pandalibrary.books.view';

function stubStorage(values: Map<string, string>, overrides: Partial<Storage> = {}) {
	const listeners: ((event: StorageEvent) => void)[] = [];
	vi.stubGlobal('window', {
		localStorage: {
			getItem: (key: string) => values.get(key) ?? null,
			setItem: (key: string, value: string) => { values.set(key, value); },
			...overrides
		} as unknown as Storage,
		addEventListener: (type: string, listener: (event: StorageEvent) => void) => {
			if (type === 'storage') listeners.push(listener);
		},
		removeEventListener: (type: string, listener: (event: StorageEvent) => void) => {
			if (type !== 'storage') return;
			const index = listeners.indexOf(listener);
			if (index >= 0) listeners.splice(index, 1);
		}
	});
	const emit = (key: string | null, newValue: string | null) => {
		for (const listener of [...listeners]) listener({ key, newValue } as StorageEvent);
	};
	return { values, listeners, emit };
}

beforeEach(() => {
	viewMode.mode = 'grid';
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('view mode store', () => {
	it('defaults to grid', () => {
		expect(viewMode.mode).toBe('grid');
	});

	it('migrates the legacy /books key without deleting it', () => {
		const { values } = stubStorage(new Map([[LEGACY_KEY, 'list']]));
		const dispose = initializeViewMode();
		expect(viewMode.mode).toBe('list');
		expect(values.get(STORAGE_KEY)).toBe('list');
		expect(values.get(LEGACY_KEY)).toBe('list');
		dispose();
	});

	it('ignores an invalid legacy value', () => {
		const { values } = stubStorage(new Map([[LEGACY_KEY, '{"mode":"list"}']]));
		const dispose = initializeViewMode();
		expect(viewMode.mode).toBe('grid');
		expect(values.has(STORAGE_KEY)).toBe(false);
		dispose();
	});

	it('falls back to grid for an invalid stored value', () => {
		const { values } = stubStorage(new Map([[STORAGE_KEY, 'tiles']]));
		const dispose = initializeViewMode();
		expect(viewMode.mode).toBe('grid');
		expect(values.get(STORAGE_KEY)).toBe('tiles');
		dispose();
	});

	it('does not migrate over a present but invalid new value', () => {
		const { values } = stubStorage(new Map([[STORAGE_KEY, 'tiles'], [LEGACY_KEY, 'list']]));
		const dispose = initializeViewMode();
		expect(viewMode.mode).toBe('grid');
		expect(values.get(STORAGE_KEY)).toBe('tiles');
		dispose();
	});

	it('falls back to grid when reading storage throws during init', () => {
		stubStorage(new Map([[LEGACY_KEY, 'list']]), {
			getItem() { throw new Error('SecurityError'); }
		});
		expect(() => initializeViewMode()).not.toThrow();
		expect(viewMode.mode).toBe('grid');
	});

	it('still applies the legacy mode in memory when seeding the new key throws', () => {
		const { values } = stubStorage(new Map([[LEGACY_KEY, 'list']]), {
			setItem() { throw new Error('QuotaExceededError'); }
		});
		expect(() => initializeViewMode()).not.toThrow();
		expect(viewMode.mode).toBe('list');
		expect(values.has(STORAGE_KEY)).toBe(false);
	});

	it('prefers the new key over the legacy key', () => {
		const { values } = stubStorage(new Map([[STORAGE_KEY, 'grid'], [LEGACY_KEY, 'list']]));
		const dispose = initializeViewMode();
		expect(viewMode.mode).toBe('grid');
		expect(values.get(LEGACY_KEY)).toBe('list');
		dispose();
	});

	it('persists the selected mode', () => {
		const { values } = stubStorage(new Map());
		setViewMode('list');
		expect(viewMode.mode).toBe('list');
		expect(values.get(STORAGE_KEY)).toBe('list');
	});

	it('ignores an invalid mode', () => {
		const { values } = stubStorage(new Map());
		setViewMode('tiles' as unknown as 'grid');
		expect(viewMode.mode).toBe('grid');
		expect(values.has(STORAGE_KEY)).toBe(false);
	});

	it('never writes the legacy key', () => {
		const { values } = stubStorage(new Map([[LEGACY_KEY, 'list']]));
		setViewMode('grid');
		expect(values.get(STORAGE_KEY)).toBe('grid');
		expect(values.get(LEGACY_KEY)).toBe('list');
	});

	it('still updates in memory when storage throws', () => {
		stubStorage(new Map(), {
			getItem() { throw new Error('SecurityError'); },
			setItem() { throw new Error('QuotaExceededError'); }
		});
		expect(() => setViewMode('list')).not.toThrow();
		expect(viewMode.mode).toBe('list');
	});

	it('follows a cross-tab change on the shared key', () => {
		const { values, emit } = stubStorage(new Map());
		const dispose = initializeViewMode();
		emit(STORAGE_KEY, 'list');
		expect(viewMode.mode).toBe('list');
		// The event only updates memory; storage already holds the written value.
		expect(values.has(STORAGE_KEY)).toBe(false);
		dispose();
	});

	it('ignores a cross-tab change on the legacy key', () => {
		const { values, emit } = stubStorage(new Map());
		const dispose = initializeViewMode();
		emit(LEGACY_KEY, 'list');
		expect(viewMode.mode).toBe('grid');
		expect(values.has(STORAGE_KEY)).toBe(false);
		dispose();
	});

	it('ignores storage events with an invalid value, a null key, or a null value', () => {
		const { emit } = stubStorage(new Map());
		const dispose = initializeViewMode();
		emit(STORAGE_KEY, 'tiles');
		expect(viewMode.mode).toBe('grid');
		emit(null, 'list');
		expect(viewMode.mode).toBe('grid');
		emit(STORAGE_KEY, null);
		expect(viewMode.mode).toBe('grid');
		dispose();
	});

	it('leaves unrelated keys and repeated values alone', () => {
		const { values, emit } = stubStorage(new Map());
		const dispose = initializeViewMode();
		emit('pandalibrary.book-display', 'list');
		expect(viewMode.mode).toBe('grid');
		emit(STORAGE_KEY, 'grid');
		expect(viewMode.mode).toBe('grid');
		expect(values.has(STORAGE_KEY)).toBe(false);
		dispose();
	});

	it('stops following changes after cleanup', () => {
		const { listeners, emit } = stubStorage(new Map());
		const dispose = initializeViewMode();
		expect(listeners.length).toBe(1);
		dispose();
		expect(listeners.length).toBe(0);
		emit(STORAGE_KEY, 'list');
		expect(viewMode.mode).toBe('grid');
	});
});
