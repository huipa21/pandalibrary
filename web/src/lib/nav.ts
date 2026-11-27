import * as m from '#lib/paraglide/messages.js';
import type { IconName } from '#lib/bookview/Icon.svelte';

export interface NavigationItem {
	readonly id: string;
	readonly href: string;
	readonly label: () => string;
	readonly icon: IconName;
	/** When set, the entry is only shown to viewers with this role. The server still authorizes every request. */
	readonly role?: string;
	/**
	 * `exact` marks the entry active only on its own path; `section` (the default) also marks it
	 * active on descendant paths such as `/authors/4`.
	 */
	readonly match?: 'exact' | 'section';
	/** Additional path sections that belong to this entry, for example `/library/3` for Libraries. */
	readonly sections?: readonly string[];
}

/**
 * Primary sidebar entries, in product order. The computed all-book list remains
 * available at `/books` but is not a physical library or a sidebar destination.
 */
export const homeNavigation: readonly NavigationItem[] = [
	{ id: 'dashboard', href: '/', label: m['ux1.nav.dashboard'], icon: 'home', match: 'exact' },
	{ id: 'bookheap', href: '/bookheap', label: m['bh4.nav.bookheap'], icon: 'inbox', role: 'admin' },
	{ id: 'favorites', href: '/shelves/system/favorites', label: m['ux3.shelves.favorites'], icon: 'star' },
	{ id: 'notes', href: '/notes', label: m['notes.nav'], icon: 'message' }
];

export function homeNavigationFor(role: string | null | undefined): readonly NavigationItem[] {
	return homeNavigation.filter((item) => item.role === undefined || item.role === role);
}

/** Statistics are distinct views of the same visible reading data. */
export const navigation: readonly NavigationItem[] = [
	{ id: 'stats-books', href: '/stats/books', label: m['organize.books'], icon: 'book-open' },
	{ id: 'stats-reading', href: '/stats/reading', label: m['organize.reading'], icon: 'chart' },
	{ id: 'stats-history', href: '/stats/history', label: m['organize.history'], icon: 'clock' }
];

export function navigationFor(role: string | null | undefined): readonly NavigationItem[] {
	return navigation.filter((item) => item.role === undefined || item.role === role);
}

/** Other sidebar destinations that are not part of Home or Statistics. */
export const otherNavigation: readonly NavigationItem[] = [
	{ id: 'wordbooks', href: '/wordbooks', label: m['wordbooks.nav'], icon: 'notebook' },
	{ id: 'trash', href: '/trash', label: m['trash.nav'], icon: 'trash' }
];

export function otherNavigationFor(role: string | null | undefined): readonly NavigationItem[] {
	return otherNavigation.filter((item) => item.role === undefined || item.role === role);
}

/** Administrator-only destinations, shown in the sidebar while browsing the admin area. */
export const adminNavigation: readonly NavigationItem[] = [
	{ id: 'admin-general', href: '/admin/general', label: m['admin.tabs.general'], icon: 'settings' },
	{ id: 'admin-users', href: '/admin/users', label: m['admin.tabs.users'], icon: 'users' },
	{ id: 'admin-hidden-books', href: '/admin/hidden-books', label: m['admin.tabs.hidden_books'], icon: 'eye-off' },
	{ id: 'admin-imports', href: '/admin/imports', label: m['admin.tabs.imports'], icon: 'upload' },
	{ id: 'admin-providers', href: '/admin/providers', label: m['admin.tabs.providers'], icon: 'globe' },
	{ id: 'admin-dictionaries', href: '/admin/dictionaries', label: m['admin.tabs.dictionaries'], icon: 'book-open' },
	{ id: 'admin-maintenance', href: '/admin/maintenance', label: m['admin.tabs.maintenance'], icon: 'sliders' },
	{ id: 'admin-backup', href: '/admin/backup', label: m['admin.tabs.backup'], icon: 'download' }
];

export function adminNavigationFor(role: string | null | undefined): readonly NavigationItem[] {
	return role === 'admin' ? adminNavigation : [];
}

export function isAdminRoute(pathname: string): boolean {
	return pathname === '/admin' || pathname.startsWith('/admin/');
}

function withinSection(pathname: string, section: string): boolean {
	return pathname === section || pathname.startsWith(`${section}/`);
}

export function isActive(item: NavigationItem, pathname: string): boolean {
	const path = pathname.length > 1 ? pathname.replace(/\/+$/, '') : pathname;
	if (item.match === 'exact') return path === item.href;
	return [item.href, ...(item.sections ?? [])].some((section) => withinSection(path, section));
}

/** Reader pages give the book the full width and show the sidebar only as an on-demand drawer. */
export function isImmersiveRoute(pathname: string): boolean {
	return /^\/read\/[^/]+\/[^/]+\/?$/.test(pathname);
}
