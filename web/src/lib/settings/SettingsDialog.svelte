<script lang="ts">
	import HeapDialog from '#lib/bookheap/HeapDialog.svelte';
	import * as m from '#lib/paraglide/messages.js';
	import type { Locale } from '#lib/paraglide/runtime.js';
	import type { LanguageMode } from '#lib/shell/locale-preference.js';
	import type { SettingsTab } from './tabs.js';
	import ProfileSettings from './ProfileSettings.svelte';
	import type { ProfileUser } from './types.js';
	import DatetimeSettings from './DatetimeSettings.svelte';
	import AppearanceSettings from './AppearanceSettings.svelte';
	import StorageSettings from '#lib/sync/StorageSettings.svelte';
	import ConflictsSettings from '#lib/sync/ConflictsSettings.svelte';
	import AppPasswordsSettings from './AppPasswordsSettings.svelte';

	interface Props {
		open: boolean;
		tab: SettingsTab;
		viewer: ProfileUser;
		languageMode: LanguageMode;
		onclose: () => void;
		ontab: (tab: SettingsTab) => void;
		onlocale: (locale: Locale) => void | Promise<void>;
		onsystem: () => void | Promise<void>;
		onviewer: (user: ProfileUser) => void;
	}

	let { open, tab, viewer, languageMode, onclose, ontab, onlocale, onsystem, onviewer }: Props = $props();
	let panelElement = $state<HTMLDivElement | null>(null);

	$effect(() => {
		void tab;
		if (panelElement) panelElement.scrollTop = 0;
	});

	const tabs: Array<{ id: SettingsTab; label: string }> = $derived.by(() => {
		return [
			{ id: 'profile', label: m['settings.tabs.profile']() },
			{ id: 'datetime', label: m['settings.tabs.datetime']() },
			{ id: 'appearance', label: m['settings.tabs.appearance']() },
			{ id: 'storage', label: m['settings.tabs.storage']() },
			{ id: 'conflicts', label: m['settings.tabs.conflicts']() },
			{ id: 'app-passwords', label: m['settings.tabs.app_passwords']() }
		];
	});

	function focusTab(id: SettingsTab) {
		ontab(id);
		queueMicrotask(() => document.getElementById(`settings-tab-${id}`)?.focus());
	}

	function onkeydown(event: KeyboardEvent) {
		const index = tabs.findIndex((item) => item.id === tab);
		if (event.key === 'ArrowRight') {
			event.preventDefault();
			focusTab(tabs[(index + 1) % tabs.length].id);
		} else if (event.key === 'ArrowLeft') {
			event.preventDefault();
			focusTab(tabs[(index + tabs.length - 1) % tabs.length].id);
		} else if (event.key === 'Home') {
			event.preventDefault();
			focusTab(tabs[0].id);
		} else if (event.key === 'End') {
			event.preventDefault();
			focusTab(tabs[tabs.length - 1].id);
		}
	}
</script>

<HeapDialog
	id="settings-dialog"
	title={m['settings.dialog.title']()}
	{open}
	wide
	onclose={onclose}
	initialFocus={`#settings-tab-${tab}`}
>
	<button type="button" class="absolute right-4 top-4 rounded-md px-2 py-1 text-xl leading-none text-slate-500 hover:text-slate-900"
		aria-label={m['settings.close']()} onclick={onclose}>×</button>
	<div class="mt-4 flex shrink-0 flex-wrap gap-1 border-b border-slate-200 pr-8" role="tablist" tabindex="-1"
		aria-label={m['settings.dialog.tabs_label']()} {onkeydown}>
		{#each tabs as item (item.id)}
			<button
				id={`settings-tab-${item.id}`}
				type="button"
				role="tab"
				aria-selected={tab === item.id}
				aria-controls={`settings-panel-${item.id}`}
				tabindex={tab === item.id ? 0 : -1}
				class="rounded-t-md px-3 py-2 text-sm font-medium {tab === item.id
					? 'border-b-2 border-emerald-600 text-emerald-800'
					: 'text-slate-600 hover:text-slate-900'}"
				onclick={() => ontab(item.id)}
			>
				{item.label}
			</button>
		{/each}
	</div>
	<div
		bind:this={panelElement}
		id={`settings-panel-${tab}`}
		class="settings-dialog-panel min-h-0 flex-1 overflow-y-auto overscroll-contain pt-5"
		role="tabpanel"
		aria-labelledby={`settings-tab-${tab}`}
	>
		{#if tab === 'profile'}
			<ProfileSettings {viewer} onupdated={onviewer} />
		{:else if tab === 'datetime'}
			<DatetimeSettings account={viewer.id} mode={languageMode} {onlocale} {onsystem} />
		{:else if tab === 'appearance'}
			<AppearanceSettings />
		{:else if tab === 'storage'}
			<StorageSettings />
		{:else if tab === 'conflicts'}
			<ConflictsSettings />
		{:else if tab === 'app-passwords'}
			<AppPasswordsSettings />
		{/if}
	</div>
</HeapDialog>

<style>
	:global(dialog#settings-dialog) {
		display: flex;
		height: min(90dvh, 48rem);
		max-height: 90dvh;
		flex-direction: column;
		overflow: hidden;
	}

	:global(#settings-dialog .settings-dialog-panel) {
		scrollbar-gutter: stable;
	}
</style>
