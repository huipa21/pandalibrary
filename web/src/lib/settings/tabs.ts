export const SETTINGS_TABS = ['profile', 'datetime', 'appearance', 'storage', 'conflicts', 'app-passwords'] as const;

export type SettingsTab = (typeof SETTINGS_TABS)[number];

export function isSettingsTab(value: string | null | undefined): value is SettingsTab {
	return value !== null && value !== undefined && SETTINGS_TABS.includes(value as SettingsTab);
}

/** Returns the tab represented by a settings URL, or null for any other route. */
export function settingsTabFromPath(pathname: string): SettingsTab | null {
	if (pathname === '/settings' || pathname === '/settings/') return 'profile';
	const match = /^\/settings\/([^/]+)\/?$/.exec(pathname);
	return match && isSettingsTab(match[1]) ? match[1] : null;
}

export function settingsPath(tab: SettingsTab): string {
	return `/settings/${tab}`;
}
