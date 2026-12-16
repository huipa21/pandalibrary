<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onMount } from 'svelte';
	import { afterNavigate, goto, pushState, replaceState } from '$app/navigation';
	import { cancelConfirmation } from '#lib/shell/confirmation.js';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale, getTextDirection, locales, setLocale, type Locale } from '#lib/paraglide/runtime.js';
	import { ApiError, api } from '#lib/api/client.js';
	import BuildVersion from '#lib/buildinfo/BuildVersion.svelte';
	import AppShell from '#lib/shell/AppShell.svelte';
	import ConfirmationDialog from '#lib/shell/ConfirmationDialog.svelte';
	import { readerChrome } from '#lib/shell/reader-chrome.js';
	import { siteStatus, startSiteStatus } from '#lib/shell/site-status.svelte.js';
	import { initializeBookDisplay } from '#lib/catalog/book-display.svelte.js';
	import { initializeViewMode } from '#lib/catalog/view-mode.svelte.js';
	import { forgetDisplayOverrides, loadUserDisplayOverrides } from '#lib/display/user.js';
	import { refreshDisplayContext } from '#lib/display/preferences.svelte.js';
	import ShelfNavigation from '#lib/shelves/ShelfNavigation.svelte';
	import { activateOffline, deactivateOffline, offlineStatus, rememberedViewer, syncNow } from '#lib/sync/client.js';
	import {
		LOCAL_ONLY_KEY,
		LOCAL_ONLY_NOTICE_KEY,
		readLanguageMode,
		resolveLanguage,
		writeLanguageMode,
		type LanguageMode
	} from '#lib/shell/locale-preference.js';
	import { withSessionLock } from '#lib/sync/engine.js';
	import { applyTheme, readTheme } from '#lib/shell/theme.js';
	import SettingsDialog from '#lib/settings/SettingsDialog.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import ToastRegion from '#lib/ui/ToastRegion.svelte';
	import { clearErrorToasts } from '#lib/ui/toast.svelte.js';
	import type { ProfileUser } from '#lib/settings/types.js';
	import { settingsPath, settingsTabFromPath, type SettingsTab } from '#lib/settings/tabs.js';
	import './layout.css';
	import type { LayoutProps } from './$types';

	afterNavigate(cancelConfirmation);

	/** Path of the last navigation this layout has seen, seeded with the entry path so mounting clears nothing. */
	let navigatedPath = page.url.pathname;

	// A persistent error describes the page it was raised on, so it must not float over the next route.
	afterNavigate(() => {
		const path = page.url.pathname;
		if (path === navigatedPath) return;
		navigatedPath = path;
		clearErrorToasts();
	});

	function updateDocumentLocale() {
		// The embedded SPA's static HTML cannot reflect the viewer's locale.
		const locale = getLocale();
		document.documentElement.lang = locale;
		document.documentElement.dir = getTextDirection(locale);
		refreshDisplayContext();
	}

	interface Viewer {
		id: number;
		username: string;
		display_name: string;
		email: string;
		role: string;
		locale: Locale;
		must_change_password: boolean;
	}

	let { children }: LayoutProps = $props();
	let viewer = $state<Viewer | null>(null);
	let checkingAuth = $state(true);
	let authError = $state('');
	let offlineNotice = $state('');
	let languageNotice = $state('');
	let preserveDeviceLocale = $state(false);
	let languageMode = $state<LanguageMode>('system');
	let settingsOpen = $state(false);
	let settingsTab = $state<SettingsTab>('profile');
	let settingsPushed = $state(false);
	let lastSettingsPath = $state('');
	let shellPathname = $state(page.url.pathname);
	/** Ticks once a second so the maintenance countdown advances without a poll. */
	let clock = $state(Date.now());
	const restartCountdown = $derived.by(() => {
		void clock;
		const deadline = siteStatus.restartDeadline;
		return deadline === null ? null : Math.max(0, Math.ceil((deadline - clock) / 1000)) || null;
	});
	/** The deadline passed but the next poll has not noticed the outage yet. */
	const restartDue = $derived(siteStatus.restartDeadline !== null && clock >= siteStatus.restartDeadline);
	const publicRoute = $derived(
		page.url.pathname === '/login' ||
			page.url.pathname === '/setup' ||
			page.url.pathname === '/reset-password'
	);
	const pendingPasswordReset = $derived(viewer?.must_change_password === true);

	if (typeof document !== 'undefined') {
		applyTheme(readTheme());
		updateDocumentLocale();
	}

	onMount(() => {
		const disposeBookDisplay = initializeBookDisplay();
		const disposeViewMode = initializeViewMode();
		const stopSiteStatus = startSiteStatus();
		const clockTimer = setInterval(() => {
			clock = Date.now();
		}, 1000);
		refreshDisplayContext();
		const accountChanged = () => {
			viewer = null;
			clearLocalLanguageOverride();
			window.location.reload();
		};
		window.addEventListener('pandalibrary-account-invalid', accountChanged);
		try {
			languageMode = readLanguageMode(window.localStorage);
			preserveDeviceLocale = window.localStorage.getItem(LOCAL_ONLY_KEY) === '1';
			if (window.localStorage.getItem(LOCAL_ONLY_NOTICE_KEY) === '1') {
				window.localStorage.removeItem(LOCAL_ONLY_NOTICE_KEY);
				languageNotice = m['hm1.language.local_only']();
			}
		} catch (error) {
			console.error('Could not read the language-change notice', error);
		}
		void checkAuth();
		return () => {
			clearInterval(clockTimer);
			window.removeEventListener('pandalibrary-account-invalid', accountChanged);
			disposeBookDisplay();
			disposeViewMode();
			stopSiteStatus();
		};
	});

	async function checkAuth() {
		const path = page.url.pathname;
		try {
			try {
				// `/auth/me` is the common path. Only unauthenticated visitors need the
				// setup probe, so avoid an extra round trip before every page load.
				const response = await api.request<{ user: Viewer }>('/auth/me');
				if (response.user.must_change_password) {
					// While the reset is pending every other endpoint answers 403, so the
					// shell must neither prefetch account data nor cache an offline identity
					// (a cached identity would let the gate be bypassed offline).
					viewer = response.user;
					await applyLocale(response.user.locale);
					if (path !== '/reset-password') await goto('/reset-password');
				} else {
					// The response was just verified, so activateOffline need not repeat it.
					await activateOffline(response.user, false, true);
					viewer = response.user;
					void loadUserDisplayOverrides(response.user.id);
					await applyLocale(response.user.locale);
					if (path === '/reset-password' || path === '/login' || path === '/setup') await goto('/');
				}
			} catch (error) {
				if (error instanceof ApiError && error.status === 401) {
					clearLocalLanguageOverride();
					if (await alignSystemLocale()) return;
					await deactivateOffline();
					const setup = await api.request<{ required: boolean }>('/setup');
					if (setup.required) {
						if (path !== '/setup') await goto('/setup');
					} else if (path !== '/login') {
						await goto('/login');
					}
				} else {
					throw error;
				}
			}
		} catch (error) {
			if (error instanceof TypeError && path !== '/login' && path !== '/setup') {
				try {
					const remembered = await rememberedViewer();
					if (remembered) {
						await activateOffline(remembered, true);
						// A pending reset is never cached, so a remembered session is never pending.
						viewer = { ...remembered, email: '', must_change_password: false };
						void loadUserDisplayOverrides(remembered.id);
						await applyLocale(remembered.locale);
						return;
					}
				} catch (storageError) {
					console.error('Could not restore the offline session', storageError);
				}
			}
			console.error('Could not check the authenticated session', error);
			authError = m['auth.error.connection']();
		} finally {
			checkingAuth = false;
		}
	}

	async function applyLocale(accountLocale: Locale): Promise<void> {
		if (preserveDeviceLocale) {
			updateDocumentLocale();
			return;
		}
		if (languageMode === 'account') {
			await setLocale(accountLocale, { reload: false });
			updateDocumentLocale();
			return;
		}
		const desired = resolveLanguage('system', accountLocale, navigator.languages);
		if (getLocale() !== desired) {
			// The SPA was rendered with the previous cookie locale. A reload is the
			// only way to rebuild every Paraglide message in the new language.
			await setLocale(desired);
			return;
		}
		await setLocale(desired, { reload: false });
		updateDocumentLocale();
	}

	/** Aligns signed-out pages with the system language; returns true when a reload started. */
	async function alignSystemLocale(): Promise<boolean> {
		if (languageMode !== 'system') return false;
		const desired = resolveLanguage('system', 'en', navigator.languages);
		if (getLocale() === desired) return false;
		await setLocale(desired);
		return true;
	}

	async function resetLocale() {
		languageMode = 'system';
		writeLanguageMode(window.localStorage, 'system');
		clearLocalLanguageOverride();
		await applyLocale(viewer?.locale ?? 'en');
	}

	async function changeLocale(locale: Locale) {
		if (!locales.includes(locale)) {
			console.error('Rejected unsupported locale', locale);
			return;
		}
		languageMode = 'account';
		writeLanguageMode(window.localStorage, 'account');
		if (viewer) {
			try {
				await api.request<{ user: Viewer }, { locale: Locale }>(
					'/me/profile',
					{ method: 'PATCH', body: { locale } }
				);
				viewer = { ...viewer, locale };
				clearLocalLanguageOverride();
			} catch (error) {
				console.error('Could not save the selected language to the account', error);
				preserveDeviceLocale = true;
				try {
					window.localStorage.setItem(LOCAL_ONLY_KEY, '1');
					window.localStorage.setItem(LOCAL_ONLY_NOTICE_KEY, '1');
				} catch (storageError) {
					console.error('Could not save the language-change notice', storageError);
				}
			}
		}
		await setLocale(locale);
	}

	function openSettings(tab: SettingsTab = 'profile') {
		if (!viewer) return;
		const target = settingsPath(tab);
		if (settingsOpen) {
			settingsTab = tab;
			replaceState(target, history.state);
			return;
		}
		settingsPushed = true;
		settingsTab = tab;
		settingsOpen = true;
		pushState(target, { ...(history.state ?? {}), settingsDialog: true });
	}

	function changeSettingsTab(tab: SettingsTab) {
		if (!settingsOpen) {
			openSettings(tab);
			return;
		}
		settingsTab = tab;
		replaceState(settingsPath(tab), history.state);
	}

	function closeSettings() {
		settingsOpen = false;
		if (settingsPushed) {
			settingsPushed = false;
			history.back();
			return;
		}
		void goto('/');
	}

	function updateSettingsViewer(user: ProfileUser) {
		if (!viewer) return;
		viewer = {
			...viewer,
			username: user.username,
			display_name: user.display_name,
			email: user.email,
			locale: user.locale
		};
	}

	$effect(() => {
		if (!settingsOpen) shellPathname = page.url.pathname;
	});

	$effect(() => {
		const path = page.url.pathname;
		if (path === lastSettingsPath) return;
		lastSettingsPath = path;
		const tab = settingsTabFromPath(path);
		if (tab) {
			settingsTab = tab;
			settingsOpen = true;
			if (path === '/settings' || path === '/settings/') {
				replaceState(settingsPath(tab), history.state);
			}
			return;
		}
		if (path.startsWith('/settings/')) {
			replaceState(settingsPath('profile'), history.state);
			return;
		}
		settingsOpen = false;
		settingsPushed = false;
	});

	function clearLocalLanguageOverride() {
		preserveDeviceLocale = false;
		try {
			window.localStorage.removeItem(LOCAL_ONLY_KEY);
			window.localStorage.removeItem(LOCAL_ONLY_NOTICE_KEY);
		} catch (error) {
			console.error('Could not clear the local language override', error);
		}
	}

	async function logout() {
		try {
			await withSessionLock(async () => {
				await api.request<{ logged_out: boolean }>('/auth/logout', { method: 'POST', body: {} });
				await deactivateOffline();
			});
			viewer = null;
			clearLocalLanguageOverride();
			forgetDisplayOverrides();
			if (await alignSystemLocale()) return;
			await goto('/login');
		} catch (error) {
			console.error('Could not sign out', error);
			authError = m['auth.error.logout']();
		}
	}

	async function retryOfflineSync() {
		offlineNotice = '';
		try {
			const result = await syncNow(true);
			if (!result.issues) offlineNotice = m['offline.status.synced']();
		} catch (error) {
			console.error('Could not retry offline synchronization', error);
		}
	}
</script>

<svelte:head>
	<title>{m['common.app_name']()}</title>
	<meta name="description" content={m['home.description']()} />
</svelte:head>

<ConfirmationDialog />
{#if pendingPasswordReset}
	{@render children()}
{:else}
<AppShell pathname={shellPathname} {viewer} onlogout={logout} onlocale={changeLocale}
	onsettings={openSettings}>
	{#snippet shelves()}
		<ShelfNavigation pathname={page.url.pathname} />
	{/snippet}
	{#snippet footer()}
		<BuildVersion />
	{/snippet}

	{#if authError}
		<AppMessage kind="error" message={authError} class="mb-4" />
	{:else if checkingAuth && !publicRoute}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['auth.loading']()}</p>
	{:else}
		{#if $readerChrome !== 'full' && siteStatus.maintenance.enabled}
			<div class="mb-6 flex flex-wrap items-center gap-3 rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-950">
				<p class="font-medium">{m['site.maintenance.title']()}</p>
				<p>{m['site.maintenance.read_only']()} {m['site.maintenance.records_lost']()}</p>
				{#if restartCountdown !== null}
					<p class="tabular-nums">{m['site.maintenance.restarting_in']({ seconds: restartCountdown })}</p>
				{/if}
				{#if siteStatus.restarting || restartDue}
					<p role="status">{m['site.maintenance.restarting']()}</p>
				{/if}
				{#if viewer?.role === 'admin'}
					<a class="font-medium underline focus-visible:outline-2" href="/admin/backup">
						{m['site.maintenance.admin_link']()}
					</a>
				{/if}
			</div>
		{/if}
		{#if $readerChrome !== 'full' && viewer && (!$offlineStatus.available || !$offlineStatus.online || $offlineStatus.issues || $offlineStatus.error || $offlineStatus.pending)}
			<div class="mb-6 flex flex-wrap items-center gap-3 rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-950">
				<p role="status">
					{#if !$offlineStatus.available}
						{m['offline.status.unavailable']()}
					{:else if !$offlineStatus.online}
						{m['offline.status.offline']()}
					{:else if $offlineStatus.issues}
						{m['offline.status.conflict']()}
					{:else if $offlineStatus.error}
						{m['offline.status.failed']()}
					{:else}
						{m['offline.status.pending']()}
					{/if}
				</p>
				{#if $offlineStatus.issues}
					<a class="font-medium underline focus-visible:outline-2" href="/settings/conflicts">
						{m['offline.outbox.review']()}
					</a>
				{/if}
				{#if $offlineStatus.available && $offlineStatus.online}
					<button class="font-medium underline focus-visible:outline-2" onclick={retryOfflineSync}>
						{m['offline.retry_sync']()}
					</button>
				{/if}
			</div>
		{/if}
		{#if $readerChrome !== 'full' && offlineNotice}<AppMessage kind="success" message={offlineNotice} class="mb-4" />{/if}
		{#if $readerChrome !== 'full' && languageNotice}<AppMessage kind="info" message={languageNotice} class="mb-4" />{/if}
		{@render children()}
	{/if}
</AppShell>
{/if}
<ToastRegion />
{#if viewer && !viewer.must_change_password}
	<SettingsDialog
		open={settingsOpen}
		tab={settingsTab}
		viewer={viewer}
		onclose={closeSettings}
		ontab={changeSettingsTab}
		onviewer={updateSettingsViewer}
	/>
{/if}
