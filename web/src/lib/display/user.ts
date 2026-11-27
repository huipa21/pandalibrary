import type { JsonValue } from '#lib/api/client.js';
import { getSettings, type Mutation } from '#lib/reader/api.js';
import { saveMutation } from '#lib/sync/client.js';
import {
	DISPLAY_SETTINGS_KEY,
	parseDisplayOverrides,
	type DisplayOverrides
} from './model.js';
import { clearDisplayOverrides, setDisplayOverrides } from './preferences.svelte.js';

const CACHE_PREFIX = 'pandalibrary.display.user.';
const loading = new Map<number, Promise<void>>();

function storage(): Storage | null {
	try {
		return typeof localStorage === 'undefined' ? null : localStorage;
	} catch {
		return null;
	}
}

function cacheKey(account: number): string {
	return `${CACHE_PREFIX}${account}.v1`;
}

function readCache(account: number): DisplayOverrides | null {
	try {
		const raw = storage()?.getItem(cacheKey(account));
		return raw ? parseDisplayOverrides(JSON.parse(raw)) : null;
	} catch {
		return null;
	}
}

function writeCache(account: number, overrides: DisplayOverrides): void {
	try {
		storage()?.setItem(cacheKey(account), JSON.stringify(overrides));
	} catch {
		// A full or blocked storage area must not break rendering.
	}
}

/** Applies the last known account-specific overrides before any network request. */
export function restoreCachedDisplayOverrides(account: number): void {
	const cached = readCache(account);
	if (cached) setDisplayOverrides(cached);
}

/**
 * Loads the signed-in user's `display.preferences.v1` row. The cached value is applied first so
 * offline sessions keep their chosen format; a successful server read becomes authoritative.
 */
export function loadUserDisplayOverrides(account: number): Promise<void> {
	const running = loading.get(account);
	if (running) return running;
	const operation = (async () => {
		const cached = readCache(account);
		if (cached) setDisplayOverrides(cached);
		try {
			const settings = await getSettings();
			const row = settings.find((item) => item.key === DISPLAY_SETTINGS_KEY);
			const parsed = row ? parseDisplayOverrides(row.value) : null;
			const next = parsed ?? { version: 1 };
			setDisplayOverrides(next);
			writeCache(account, next);
		} catch (error) {
			// Offline or a transient failure: keep the cached preference.
			console.warn('Could not load display preferences', error);
		}
	})().finally(() => {
		loading.delete(account);
	});
	loading.set(account, operation);
	return operation;
}

/**
 * Records a signed-in user's overrides through the durable outbox. Returns `queued` when the
 * browser is offline; the preference still applies locally and is pushed on reconnect.
 */
export async function saveUserDisplayOverrides(
	account: number,
	overrides: DisplayOverrides
): Promise<'applied' | 'queued'> {
	setDisplayOverrides(overrides);
	writeCache(account, overrides);
	const mutation: Mutation = {
		entity: 'user_settings',
		key: DISPLAY_SETTINGS_KEY,
		op: 'upsert',
		data: { value: overrides as unknown as JsonValue },
		updated_at: Date.now()
	};
	return saveMutation(mutation);
}

/** Clears the active account's in-memory overrides without deleting its offline cache. */
export function forgetDisplayOverrides(): void {
	clearDisplayOverrides();
}
