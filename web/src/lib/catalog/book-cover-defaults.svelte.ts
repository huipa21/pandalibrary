import { api, type JsonValue } from '#lib/api/client.js';

export type ScreenClass = 'phone' | 'tablet' | 'small_screen' | 'large_screen';

export interface CoverSize {
	size: number;
	spacing: number;
}

export type CoverDefaults = { version: 1 } & Record<ScreenClass, CoverSize>;

export const SCREEN_CLASSES: readonly ScreenClass[] = [
	'phone',
	'tablet',
	'small_screen',
	'large_screen'
];

export const DEFAULT_COVER_DEFAULTS: CoverDefaults = {
	version: 1,
	phone: { size: 120, spacing: 8 },
	tablet: { size: 160, spacing: 12 },
	small_screen: { size: 208, spacing: 20 },
	large_screen: { size: 240, spacing: 24 }
};

export const COVER_DEFAULTS_CACHE_KEY = 'pandalibrary.book-cover.defaults.v1';

function storage(): Storage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		return null;
	}
}

function cloneDefaults(value: CoverDefaults): CoverDefaults {
	return {
		version: 1,
		phone: { ...value.phone },
		tablet: { ...value.tablet },
		small_screen: { ...value.small_screen },
		large_screen: { ...value.large_screen }
	};
}

export function isCoverSize(value: unknown): value is CoverSize {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) return false;
	const candidate = value as Record<string, unknown>;
	const size = candidate.size;
	const spacing = candidate.spacing;
	return typeof size === 'number' && Number.isInteger(size) && size >= 100 && size <= 280 &&
		typeof spacing === 'number' && Number.isInteger(spacing) && spacing >= 0 && spacing <= 48 &&
		spacing % 2 === 0;
}

/** Throws on a malformed server response so callers can keep a known-good cache. */
export function parseCoverDefaults(value: unknown): CoverDefaults {
	if (typeof value !== 'object' || value === null || Array.isArray(value)) {
		throw new Error('Invalid cover defaults response.');
	}
	const candidate = value as Record<string, unknown>;
	if (candidate.version !== 1) throw new Error('Invalid cover defaults response.');
	for (const screen of SCREEN_CLASSES) {
		if (!isCoverSize(candidate[screen])) throw new Error('Invalid cover defaults response.');
	}
	return {
		version: 1,
		phone: { ...(candidate.phone as CoverSize) },
		tablet: { ...(candidate.tablet as CoverSize) },
		small_screen: { ...(candidate.small_screen as CoverSize) },
		large_screen: { ...(candidate.large_screen as CoverSize) }
	};
}

export function normalizeCoverDefaults(value: unknown): CoverDefaults {
	try {
		return parseCoverDefaults(value);
	} catch {
		return cloneDefaults(DEFAULT_COVER_DEFAULTS);
	}
}

export function readCoverDefaultsCache(): CoverDefaults {
	try {
		const raw = storage()?.getItem(COVER_DEFAULTS_CACHE_KEY);
		return raw ? normalizeCoverDefaults(JSON.parse(raw)) : normalizeCoverDefaults(DEFAULT_COVER_DEFAULTS);
	} catch {
		return normalizeCoverDefaults(DEFAULT_COVER_DEFAULTS);
	}
}

export function writeCoverDefaultsCache(value: CoverDefaults): void {
	try {
		storage()?.setItem(COVER_DEFAULTS_CACHE_KEY, JSON.stringify(value));
	} catch {
		// A full or blocked storage area must not break rendering.
	}
}

export const coverDefaults = $state<CoverDefaults>(readCoverDefaultsCache());

let loaded = false;
let loadPromise: Promise<void> | null = null;

/** Loads global defaults once. Cached defaults render immediately and survive an offline request. */
export async function loadCoverDefaults(force = false): Promise<void> {
	if (loaded && !force) return;
	if (loadPromise && !force) return loadPromise;
	const pending = (async () => {
		try {
			setCoverDefaults(await fetchCoverDefaults());
		} catch (error) {
			console.warn('Could not load cover defaults; keeping cached values', error);
		} finally {
			loaded = true;
		}
	})();
	loadPromise = pending;
	try {
		await pending;
	} finally {
		if (loadPromise === pending) loadPromise = null;
	}
}

export function setCoverDefaults(next: CoverDefaults): void {
	const normalized = normalizeCoverDefaults(next);
	Object.assign(coverDefaults, cloneDefaults(normalized));
	writeCoverDefaultsCache(normalized);
	loaded = true;
}

/** Reads the public site defaults. */
export async function fetchCoverDefaults(): Promise<CoverDefaults> {
	const value = await api.request<unknown>('/book-cover', { cache: 'no-store' });
	return parseCoverDefaults(value);
}

/** Replaces the site defaults. Administrator session required by the server. */
export async function saveCoverDefaults(next: CoverDefaults): Promise<CoverDefaults> {
	const value = await api.request<unknown, JsonValue>('/admin/book-cover', {
		method: 'PUT',
		body: next as unknown as JsonValue
	});
	return parseCoverDefaults(value);
}
