import { beforeEach, describe, expect, it, vi } from 'vitest';
import { DISPLAY_SETTINGS_KEY } from './model.js';

const mocks = vi.hoisted(() => ({
	getSettings: vi.fn(),
	saveMutation: vi.fn(),
	setDisplayOverrides: vi.fn(),
	clearDisplayOverrides: vi.fn()
}));

vi.mock('#lib/reader/api.js', () => ({ getSettings: mocks.getSettings }));
vi.mock('#lib/sync/client.js', () => ({ saveMutation: mocks.saveMutation }));
vi.mock('./preferences.svelte.js', () => ({
	setDisplayOverrides: mocks.setDisplayOverrides,
	clearDisplayOverrides: mocks.clearDisplayOverrides
}));

import {
	loadUserDisplayOverrides,
	restoreCachedDisplayOverrides,
	saveUserDisplayOverrides,
	forgetDisplayOverrides
} from './user.js';

function installStorage() {
	const values = new Map<string, string>();
	vi.stubGlobal('localStorage', {
		getItem: (key: string) => values.get(key) ?? null,
		setItem: (key: string, value: string) => values.set(key, value),
		removeItem: (key: string) => values.delete(key),
		clear: () => values.clear()
	} satisfies Partial<Storage>);
}

describe('signed-in display preferences', () => {
	beforeEach(() => {
		vi.clearAllMocks();
		installStorage();
	});

	it('loads the server row and caches it', async () => {
		mocks.getSettings.mockResolvedValue([{
			key: DISPLAY_SETTINGS_KEY,
			value: { version: 1, time_zone: 'Europe/Berlin', format_locale: 'en-GB' },
			updated_at: '2026-11-21T00:00:00Z',
			rev: 4
		}]);
		await loadUserDisplayOverrides(77);
		const expected = {
			version: 1,
			time_zone: 'Europe/Berlin',
			format_locale: 'en-GB',
			date_format: undefined,
			time_format: undefined
		};
		expect(mocks.setDisplayOverrides).toHaveBeenCalledWith(expected);
		expect(localStorage.getItem('pandalibrary.display.user.77.v1')).toContain('Europe/Berlin');
	});

	it('restores the cached override before the network settles', async () => {
		localStorage.setItem('pandalibrary.display.user.8.v1', JSON.stringify({
			version: 1, time_zone: 'Asia/Tokyo'
		}));
		restoreCachedDisplayOverrides(8);
		expect(mocks.setDisplayOverrides).toHaveBeenCalledWith({
			version: 1,
			time_zone: 'Asia/Tokyo',
			format_locale: undefined,
			date_format: undefined,
			time_format: undefined
		});
	});

	it('writes overrides through the durable outbox', async () => {
		mocks.saveMutation.mockResolvedValue('queued');
		const overrides = {
			version: 1 as const,
			time_zone: 'UTC',
			format_locale: 'en-US' as const,
			date_format: { kind: 'custom' as const, pattern: 'dd-mmm-yyyy' },
			time_format: { kind: 'preset' as const, id: '24h' as const }
		};
		await expect(saveUserDisplayOverrides(9, overrides)).resolves.toBe('queued');
		expect(mocks.setDisplayOverrides).toHaveBeenCalledWith(overrides);
		expect(mocks.saveMutation).toHaveBeenCalledWith(expect.objectContaining({
			entity: 'user_settings',
			key: DISPLAY_SETTINGS_KEY,
			op: 'upsert',
			data: { value: overrides }
		}));
		expect(localStorage.getItem('pandalibrary.display.user.9.v1')).toContain('dd-mmm-yyyy');
	});

	it('forgets in-memory overrides on sign-out', () => {
		forgetDisplayOverrides();
		expect(mocks.clearDisplayOverrides).toHaveBeenCalled();
	});
});
