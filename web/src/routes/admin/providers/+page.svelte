<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import ProviderDialog from '#lib/admin/ProviderDialog.svelte';
	import {
		checkAllSources,
		fetchMetadataSettings,
		listProviders,
		problemCode,
		saveMetadataSettings,
		updateProvider
	} from '#lib/admin/api.js';
	import { adminErrorKey, providerCapabilities } from '#lib/admin/form.js';
	import { providerName } from '#lib/admin/provider-name.js';
	import type {
		CheckReport,
		MetadataSettings,
		ProviderPatch,
		ProviderSettings,
		SourceCheck,
		StageResult
	} from '#lib/admin/types.js';
	import { focusRing, panelClass, smallSecondaryButton } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, helpControlClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import { translate } from '#lib/paging/translate.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import HelpPopover from '#lib/ui/HelpPopover.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let providers = $state<ProviderSettings[]>([]);
	let editing = $state<ProviderSettings | null>(null);
	let controller: AbortController | null = null;
	let settingsController: AbortController | null = null;
	let query = $state('');
	let activeQuery = $state('');

	let metadataSettings = $state<MetadataSettings | null>(null);
	let autocomplete = $state(false);
	let settingsSaving = $state(false);
	let settingsError = $state('');
	let checking = $state(false);
	let checkError = $state('');
	let report = $state<CheckReport | null>(null);
	let applying = $state(false);

	const busy = $derived(editing !== null);
	const hasRecommended = $derived(report?.providers.some((item) => item.recommended) ?? false);
	const visibleProviders = $derived.by(() => {
		const needle = activeQuery.toLowerCase();
		if (!needle) return providers;
		return providers.filter((settings) =>
			providerName(settings.provider).toLowerCase().includes(needle)
			|| settings.provider.toLowerCase().includes(needle)
		);
	});

	onMount(() => {
		void load();
		void loadSettings();
	});
	onDestroy(() => {
		controller?.abort();
		settingsController?.abort();
	});

	function enabledFirst(items: ProviderSettings[]): ProviderSettings[] {
		return items.toSorted((a, b) =>
			Number(b.enabled) - Number(a.enabled)
			|| a.priority - b.priority
			|| a.provider.localeCompare(b.provider)
		);
	}

	function search(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		activeQuery = query.trim();
	}

	async function load() {
		controller?.abort();
		const current = new AbortController();
		controller = current;
		status = 'loading';
		loadError = null;
		try {
			const result = await listProviders(current.signal);
			if (current.signal.aborted) return;
			providers = enabledFirst(result.providers);
			status = 'ready';
		} catch (cause) {
			if (current.signal.aborted) return;
			loadError = cause;
			status = 'error';
		}
	}

	/** Settings load independently: an unavailable endpoint leaves the switch off and disabled, not the page broken. */
	async function loadSettings() {
		settingsController?.abort();
		const current = new AbortController();
		settingsController = current;
		try {
			const settings = await fetchMetadataSettings(current.signal);
			if (current.signal.aborted) return;
			metadataSettings = settings;
			autocomplete = settings.auto_complete;
		} catch {
			if (current.signal.aborted) return;
			metadataSettings = null;
			autocomplete = false;
		}
	}

	function checkStages(check: SourceCheck): { label: string; result: StageResult }[] {
		return [
			{ label: translate('admin.providers.stage.network'), result: check.network },
			{ label: translate('admin.providers.stage.lookup'), result: check.lookup },
			{ label: translate('admin.providers.stage.cover'), result: check.cover }
		];
	}

	/** The switch is off until settings load, and each toggle writes the whole settings object back. */
	async function toggleAutocomplete() {
		const current = metadataSettings;
		if (!current || settingsSaving || checking || applying || busy) return;
		const next = !autocomplete;
		settingsSaving = true;
		settingsError = '';
		try {
			const saved = await saveMetadataSettings({ ...current, auto_complete: next });
			metadataSettings = saved;
			autocomplete = saved.auto_complete;
		} catch (cause) {
			autocomplete = current.auto_complete;
			settingsError = translate('admin.providers.error.settings_save', { code: problemCode(cause) });
		} finally {
			settingsSaving = false;
		}
	}

	/** A check is read-only: it never writes provider enabled states or priorities. */
	async function runCheck() {
		if (checking || applying || busy) return;
		checking = true;
		checkError = '';
		report = null;
		try {
			report = await checkAllSources([]);
		} catch (cause) {
			checkError = translate('admin.providers.error.check_source', { code: problemCode(cause) });
		} finally {
			checking = false;
		}
	}

	/** Only an explicit administrator click persists the recommended priorities. */
	async function applyRecommended() {
		const current = report;
		if (!current || applying || checking || busy) return;
		const recommended = current.providers.filter((item) => item.recommended);
		if (recommended.length === 0) return;
		applying = true;
		checkError = '';
		try {
			for (const item of recommended) {
				const updated = await updateProvider(item.provider, {
					enabled: true,
					priority: item.recommended_priority
				});
				providers = enabledFirst(
					providers.map((row) => (row.provider === updated.provider ? updated : row))
				);
			}
			report = null;
		} catch (cause) {
			checkError = translate('admin.providers.error.check_source', { code: problemCode(cause) });
		} finally {
			applying = false;
		}
	}

	function tokenLabel(settings: ProviderSettings): string {
		const capabilities = providerCapabilities(settings.provider);
		if (capabilities.token === 'none') return m['admin.providers.token_not_used']();
		return settings.has_token ? m['admin.providers.token_stored']() : m['admin.providers.token_missing']();
	}

	async function update(patch: ProviderPatch): Promise<string | null> {
		const target = editing;
		if (!target) return null;
		try {
			const settings = await updateProvider(target.provider, patch);
			providers = enabledFirst(providers.map((item) => (item.provider === settings.provider ? settings : item)));
			// Close first so the receipt is not pushed behind the modal's top layer.
			editing = null;
			pushToast({ kind: 'success', message: m['admin.providers.saved']({ name: providerName(settings.provider) }) });
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'save_provider'));
		}
	}
</script>

<svelte:head>
	<title>{m['admin.providers.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="providers-heading">
	<h1 id="providers-heading" class="sr-only">{m['admin.providers.title']()}</h1>

	{#if editing}
		<ProviderDialog open settings={editing} onclose={() => (editing = null)} onupdate={update} />
	{/if}

	<section class={panelClass} aria-busy={status === 'loading'}>
		<div class="flex flex-wrap items-center gap-2">
			<form role="search" aria-label={m['admin.providers.search']()} class="flex w-full min-w-0 max-w-xs sm:max-w-sm" onsubmit={search}>
				<SearchField
					id="admin-providers-search"
					name="q"
					class="min-w-0 flex-1"
					label={m['admin.providers.search']()}
					placeholder={m['admin.providers.search_placeholder']()}
					bind:value={query}
					disabled={busy}
					onclear={() => { query = ''; activeQuery = ''; }}
				/>
			</form>
			<div class="ml-auto flex flex-wrap items-center gap-2">
				<button
					type="button"
					class={iconControlClass}
					aria-label={translate('admin.providers.check_all')}
					title={translate('admin.providers.check_all')}
					disabled={busy || checking || applying || status !== 'ready'}
					onclick={() => void runCheck()}
				>
					<Icon name="refresh" class={controlIconClass} />
				</button>

				<div class="grid gap-0.5">
					<div class="flex items-center gap-2">
						<span id="admin-providers-autocomplete-label" class="text-sm font-medium">
							{translate('admin.providers.autocomplete')}
						</span>
						<button
							type="button"
							role="switch"
							aria-checked={autocomplete}
							aria-labelledby="admin-providers-autocomplete-label"
							aria-describedby="admin-providers-autocomplete-hint"
							class={`inline-flex h-6 w-11 shrink-0 items-center rounded-full p-0.5 transition-colors disabled:opacity-60 ${autocomplete ? 'bg-emerald-600' : 'bg-slate-300'} ${focusRing}`}
							disabled={busy || checking || applying || settingsSaving || metadataSettings === null}
							onclick={() => void toggleAutocomplete()}
						>
							<span
								class={`grid size-5 place-items-center rounded-full bg-white text-slate-700 shadow-sm transition-transform ${autocomplete ? 'translate-x-5' : 'translate-x-0'}`}
							>
								<Icon name={autocomplete ? 'check' : 'x'} class="size-3" />
							</span>
						</button>
					</div>
					<p id="admin-providers-autocomplete-hint" class="text-xs text-slate-500">
						{translate('admin.providers.autocomplete_hint')}
					</p>
				</div>

				<HelpPopover popoverId="providers-help" label={m['admin.providers.title']()}>
					{#snippet trigger({ expanded, controls, toggle })}
						<button
							type="button"
							class={helpControlClass}
							aria-label={m['admin.providers.title']()}
							title={m['admin.providers.title']()}
							aria-expanded={expanded}
							aria-controls={controls}
							onclick={toggle}
						>
							<Icon name="info" class={controlIconClass} />
						</button>
					{/snippet}
					<p>{m['admin.providers.description']()}</p>
					<p>{m['admin.providers.list_hint']()}</p>
				</HelpPopover>
			</div>
		</div>

		{#if settingsError}
			<AppMessage kind="error" inline message={settingsError} />
		{/if}

		{#if status === 'ready' && checking}
			<p class="rounded-md bg-slate-50 px-3 py-2 text-sm text-slate-600" role="status">
				{translate('admin.providers.check_running')}
			</p>
		{:else if status === 'ready' && checkError}
			<AppMessage kind="error" inline message={checkError} />
		{:else if status === 'ready' && report}
			{@const current = report}
			<div class="rounded-md bg-slate-50 p-3 text-sm">
				<div class="flex flex-wrap items-center justify-between gap-2">
					<p class="font-medium">{translate('admin.providers.check_all')}</p>
					<button
						type="button"
						class={smallSecondaryButton}
						disabled={applying || !hasRecommended}
						onclick={() => void applyRecommended()}
					>
						{translate('admin.providers.recommend_apply')}
					</button>
				</div>
				<ul class="mt-2 divide-y divide-slate-200">
					{#each current.providers as item (item.provider)}
						<li class="py-2">
							<div class="flex flex-wrap items-center gap-x-2 gap-y-1">
								<span class="font-medium">{providerName(item.provider)}</span>
								{#if item.recommended}
									<span class="rounded-sm border border-emerald-200 bg-emerald-50 px-1.5 py-0.5 text-xs font-medium text-emerald-800">
										{translate('admin.providers.recommend')} · {translate('admin.providers.priority')}: {item.recommended_priority}
									</span>
								{/if}
							</div>
							<ul class="mt-1 grid gap-1 sm:grid-cols-3">
								{#each checkStages(item) as stage (stage.label)}
									<li class="flex flex-wrap items-baseline gap-x-1.5">
										<span class="text-slate-500">{stage.label}</span>
										<span class={stage.result.ok ? 'text-emerald-700' : 'text-red-700'}>
											{stage.result.ok ? translate('admin.providers.state.ok') : translate('admin.providers.state.failed')}
										</span>
										<code class="text-slate-600">{stage.result.code || '—'}</code>
										<span class="tabular-nums text-slate-500">{stage.result.rtt_ms} ms</span>
									</li>
								{/each}
							</ul>
							{#if item.error_code}
								<p class="mt-1 text-xs text-slate-600">
									{translate('admin.providers.state.failed')}: <code>{item.error_code}</code>
								</p>
							{/if}
						</li>
					{/each}
				</ul>
			</div>
		{/if}

		{#if status === 'error'}
			<AdminAlert message={translate(adminErrorKey(loadError, 'load'))} error={loadError} onretry={() => void load()} />
		{:else if status === 'loading'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.providers.loading']()}</p>
		{:else if providers.length === 0}
			<p class="text-slate-600">{m['admin.providers.empty']()}</p>
		{:else if visibleProviders.length === 0}
			<p class="text-slate-600">{m['admin.providers.no_matches']()}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-600">
						<tr>
							<th scope="col" class="py-2 pr-4">{m['admin.providers.name_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.providers.enabled_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.providers.token_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.providers.priority_label']()}</th>
						</tr>
					</thead>
					<tbody>
						{#each visibleProviders as settings (settings.provider)}
							{@const name = providerName(settings.provider)}
							{@const capabilities = providerCapabilities(settings.provider)}
							<tr class="border-b border-slate-100 hover:bg-slate-50">
								<td class="py-2 pr-4">
									<button
										type="button"
										class={`rounded-sm text-left font-medium underline-offset-4 hover:underline disabled:opacity-60 ${focusRing}`}
										disabled={busy}
										onclick={() => (editing = settings)}
									>
										{name}
									</button>
								</td>
								<td class="py-2 pr-4">
									<input
										type="checkbox"
										class="h-4 w-4 accent-emerald-600"
										checked={settings.enabled}
										disabled
										aria-label={`${name} — ${settings.enabled ? m['admin.providers.state_enabled']() : m['admin.providers.state_disabled']()}`}
									/>
								</td>
								<td class="py-2 pr-4">
									<input
										type="checkbox"
										class={`h-4 w-4 accent-emerald-600 ${capabilities.token === 'none' ? 'opacity-30' : ''}`}
										checked={capabilities.token !== 'none' && settings.has_token}
										disabled
										aria-label={`${name} — ${tokenLabel(settings)}`}
										title={tokenLabel(settings)}
									/>
								</td>
								<td class="py-2 pr-4 tabular-nums">{settings.priority}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</section>
