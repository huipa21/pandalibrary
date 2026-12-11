import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

type Store = typeof import('./book-display.svelte.js');
type CoverDefaultsStore = typeof import('./book-cover-defaults.svelte.js');

const STORAGE_KEY = 'pandalibrary.book-display';
const COVER_DEFAULTS_CACHE_KEY = 'pandalibrary.book-cover.defaults.v1';
const DEFAULTS = {
	version: 1,
	phone: { size: 120, spacing: 8 },
	tablet: { size: 160, spacing: 12 },
	small_screen: { size: 208, spacing: 20 },
	large_screen: { size: 240, spacing: 24 }
};

let store: Store;
let coverStore: CoverDefaultsStore;
let values: Map<string, string>;
let width: number;
let emit: (type: string, event: Partial<StorageEvent>) => void;

async function setup(initial: Record<string, string> = {}, initialWidth = 800): Promise<void> {
	vi.resetModules();
	values = new Map(Object.entries(initial));
	width = initialWidth;
	const listeners = new Map<string, ((event: StorageEvent) => void)[]>();
	const storage = {
		getItem: (key: string) => values.get(key) ?? null,
		setItem: (key: string, value: string) => { values.set(key, value); },
		removeItem: (key: string) => { values.delete(key); }
	} as unknown as Storage;
	vi.stubGlobal('localStorage', storage);
	vi.stubGlobal('window', {
		get innerWidth() { return width; },
		localStorage: storage,
		addEventListener: (type: string, listener: (event: StorageEvent) => void) => {
			listeners.set(type, [...(listeners.get(type) ?? []), listener]);
		},
		removeEventListener: (type: string, listener: (event: StorageEvent) => void) => {
			const current = listeners.get(type) ?? [];
			const index = current.indexOf(listener);
			if (index >= 0) current.splice(index, 1);
		}
	});
	vi.stubGlobal('fetch', vi.fn(async () => ({
		ok: true,
		status: 200,
		json: async () => structuredClone(DEFAULTS)
	})));
	emit = (type, event) => {
		for (const listener of [...(listeners.get(type) ?? [])]) listener(event as StorageEvent);
	};
	coverStore = await import('./book-cover-defaults.svelte.js');
	store = await import('./book-display.svelte.js');
}

beforeEach(async () => {
	await setup();
});

afterEach(() => {
	vi.restoreAllMocks();
	vi.unstubAllGlobals();
});

describe('book display presets', () => {
	it('offers four increasing cover sizes with matching spacing', () => {
		expect(store.BOOK_DISPLAY_PRESETS.map(({ id, size, spacing }) => ({ id, size, spacing }))).toEqual([
			{ id: 'small', size: 120, spacing: 8 },
			{ id: 'medium', size: 160, spacing: 12 },
			{ id: 'big', size: 208, spacing: 20 },
			{ id: 'large', size: 240, spacing: 24 }
		]);
	});

	it('starts from the default big preset', () => {
		expect(store.bookDisplay).toMatchObject({ size: 208, spacing: 20 });
	});
});

describe('screen classes', () => {
	it('maps viewport widths to the four screen classes at the documented boundaries', () => {
		expect(store.screenClassForWidth(639)).toBe('phone');
		expect(store.screenClassForWidth(640)).toBe('tablet');
		expect(store.screenClassForWidth(1023)).toBe('tablet');
		expect(store.screenClassForWidth(1024)).toBe('small_screen');
		expect(store.screenClassForWidth(1279)).toBe('small_screen');
		expect(store.screenClassForWidth(1280)).toBe('large_screen');
	});
});

describe('cover-size choices', () => {
	it('uses auto defaults until an override is saved, then clears back to auto', async () => {
		const dispose = store.initializeBookDisplay();
		await coverStore.loadCoverDefaults();
		expect(store.bookDisplay).toMatchObject({ size: 160, spacing: 12 });
		expect(store.currentBookDisplayChoice()).toBe('auto');

		store.updateBookDisplay({ size: 180, spacing: 18 });
		expect(store.bookDisplay).toMatchObject({ size: 180, spacing: 18 });
		expect(values.get(STORAGE_KEY)).toBe('{"version":2,"overrides":{"tablet":{"size":180,"spacing":18}}}');
		expect(store.currentBookDisplayChoice()).toBe('custom');

		store.applyBookDisplayPreset('large');
		expect(store.bookDisplay).toMatchObject({ size: 240, spacing: 24 });
		expect(values.get(STORAGE_KEY)).toBe('{"version":2,"overrides":{"tablet":{"size":240,"spacing":24}}}');
		expect(store.currentBookDisplayChoice()).toBe('large');

		store.resetBookDisplay();
		expect(store.bookDisplay).toMatchObject({ size: 160, spacing: 12 });
		expect(values.has(STORAGE_KEY)).toBe(false);
		expect(store.currentBookDisplayChoice()).toBe('auto');
		dispose();
	});

	it('keeps manual sizes scoped to their screen class', async () => {
		const dispose = store.initializeBookDisplay();
		await coverStore.loadCoverDefaults();
		store.updateBookDisplay({ size: 180, spacing: 18 });
		expect(store.currentBookDisplayChoice()).toBe('custom');

		width = 1300;
		emit('resize', {});
		expect(store.bookDisplay).toMatchObject({ size: 240, spacing: 24 });
		expect(store.currentBookDisplayChoice()).toBe('auto');

		width = 639;
		emit('resize', {});
		expect(store.bookDisplay).toMatchObject({ size: 120, spacing: 8 });
		expect(store.currentBookDisplayChoice()).toBe('auto');

		width = 800;
		emit('resize', {});
		expect(store.bookDisplay).toMatchObject({ size: 180, spacing: 18 });
		expect(store.currentBookDisplayChoice()).toBe('custom');
		dispose();
	});

	it('migrates the legacy single override to the current screen class', async () => {
		await setup({ [STORAGE_KEY]: '{"size":140,"spacing":10}' }, 800);
		const dispose = store.initializeBookDisplay();
		await coverStore.loadCoverDefaults();
		expect(store.bookDisplay).toMatchObject({ size: 140, spacing: 10 });
		expect(store.currentBookDisplayChoice()).toBe('custom');
		expect(values.get(STORAGE_KEY)).toBe('{"version":2,"overrides":{"tablet":{"size":140,"spacing":10}}}');

		width = 639;
		emit('resize', {});
		expect(store.bookDisplay).toMatchObject({ size: 120, spacing: 8 });
		dispose();
	});

	it('ignores malformed saved overrides', async () => {
		await setup({ [STORAGE_KEY]: '{not json' });
		const error = vi.spyOn(console, 'error').mockImplementation(() => {});
		const dispose = store.initializeBookDisplay();
		expect(error).toHaveBeenCalled();
		expect(store.bookDisplay).toMatchObject({ size: 160, spacing: 12 });
		expect(store.currentBookDisplayChoice()).toBe('auto');

		emit('storage', { key: STORAGE_KEY, newValue: '{"size":90,"spacing":8}' });
		expect(store.bookDisplay).toMatchObject({ size: 160, spacing: 12 });
		expect(store.currentBookDisplayChoice()).toBe('auto');
		dispose();
	});

	it('tracks resize and cross-tab storage changes', async () => {
		await setup({}, 639);
		const dispose = store.initializeBookDisplay();
		await coverStore.loadCoverDefaults();
		expect(store.bookDisplay).toMatchObject({ size: 120, spacing: 8 });

		width = 1300;
		emit('resize', {});
		expect(store.bookDisplay).toMatchObject({ size: 240, spacing: 24 });

		emit('storage', {
			key: STORAGE_KEY,
			newValue: '{"version":2,"overrides":{"large_screen":{"size":140,"spacing":10}}}'
		});
		expect(store.bookDisplay).toMatchObject({ size: 140, spacing: 10 });
		emit('storage', { key: STORAGE_KEY, newValue: '{"size":150,"spacing":12}' });
		expect(store.bookDisplay).toMatchObject({ size: 150, spacing: 12 });
		emit('storage', { key: STORAGE_KEY, newValue: null });
		expect(store.bookDisplay).toMatchObject({ size: 240, spacing: 24 });

		const changed = structuredClone(DEFAULTS);
		changed.large_screen = { size: 280, spacing: 48 };
		emit('storage', { key: COVER_DEFAULTS_CACHE_KEY, newValue: JSON.stringify(changed) });
		expect(store.bookDisplay).toMatchObject({ size: 280, spacing: 48 });
		dispose();
	});
});
