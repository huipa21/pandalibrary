import { describe, expect, it } from 'vitest';
import { settingsPath, settingsTabFromPath } from './tabs.js';

describe('settings routes', () => {
	it('maps every settings path to a tab', () => {
		expect(settingsTabFromPath('/settings')).toBe('profile');
		expect(settingsTabFromPath('/settings/')).toBe('profile');
		expect(settingsTabFromPath('/settings/profile')).toBe('profile');
		expect(settingsTabFromPath('/settings/datetime/')).toBe('datetime');
		expect(settingsTabFromPath('/settings/storage')).toBe('storage');
		expect(settingsTabFromPath('/settings/conflicts')).toBe('conflicts');
		expect(settingsTabFromPath('/settings/app-passwords')).toBe('app-passwords');
	});

	it('treats the retired books tab as an unknown path', () => {
		expect(settingsTabFromPath('/settings/books')).toBeNull();
	});

	it('rejects unknown tabs and unrelated pages', () => {
		expect(settingsTabFromPath('/settings/unknown')).toBeNull();
		expect(settingsTabFromPath('/settings/appearance')).toBeNull();
		expect(settingsTabFromPath('/settings/profile/extra')).toBeNull();
		expect(settingsTabFromPath('/books')).toBeNull();
	});

	it('builds canonical tab URLs', () => {
		expect(settingsPath('datetime')).toBe('/settings/datetime');
	});
});
