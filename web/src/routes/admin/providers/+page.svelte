<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import ProviderDialog from '#lib/admin/ProviderDialog.svelte';
	import { createProvider, deleteProvider, listProviders, updateProvider } from '#lib/admin/api.js';
	import { adminErrorKey, providerCapabilities } from '#lib/admin/form.js';
	import { providerName } from '#lib/admin/provider-name.js';
	import type { ProviderCatalogEntry, ProviderCreate, ProviderPatch, ProviderSettings } from '#lib/admin/types.js';
	import { focusRing, panelClass } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import { translate } from '#lib/paging/translate.js';
	import SearchField from '#lib/search/SearchField.svelte';

	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let providers = $state<ProviderSettings[]>([]);
	let catalog = $state<ProviderCatalogEntry[]>([]);
	let creating = $state(false);
	let editing = $state<ProviderSettings | null>(null);
	let notice = $state('');
	let controller: AbortController | null = null;
	let query = $state('');
	let activeQuery = $state('');
	let showHelp = $state(false);

	const busy = $derived(creating || editing !== null);
	const visibleProviders = $derived.by(() => {
		const needle = activeQuery.toLowerCase();
		if (!needle) return providers;
		return providers.filter((settings) =>
			providerName(settings.provider).toLowerCase().includes(needle)
			|| settings.provider.toLowerCase().includes(needle)
		);
	});
	// Builtin providers that are not configured yet, ordered by their default priority.
	const available = $derived(
		catalog
			.filter((entry) => !providers.some((item) => item.provider === entry.provider))
			.sort((a, b) => a.default_priority - b.default_priority || a.provider.localeCompare(b.provider))
	);

	onMount(() => void load());
	onDestroy(() => controller?.abort());

	function byPriority(items: ProviderSettings[]): ProviderSettings[] {
		return [...items].sort((a, b) => a.priority - b.priority || a.provider.localeCompare(b.provider));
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
			providers = byPriority(result.providers);
			catalog = result.catalog;
			status = 'ready';
		} catch (cause) {
			if (current.signal.aborted) return;
			loadError = cause;
			status = 'error';
		}
	}

	function tokenLabel(settings: ProviderSettings): string {
		const capabilities = providerCapabilities(settings.provider);
		if (capabilities.token === 'none') return m['admin.providers.token_not_used']();
		return settings.has_token ? m['admin.providers.token_stored']() : m['admin.providers.token_missing']();
	}

	async function create(input: ProviderCreate): Promise<string | null> {
		notice = '';
		try {
			const settings = await createProvider(input);
			providers = byPriority([...providers, settings]);
			notice = m['admin.providers.created']({ name: providerName(settings.provider) });
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'create_provider'));
		}
	}

	async function update(patch: ProviderPatch): Promise<string | null> {
		const target = editing;
		if (!target) return null;
		notice = '';
		try {
			const settings = await updateProvider(target.provider, patch);
			providers = byPriority(providers.map((item) => (item.provider === settings.provider ? settings : item)));
			notice = m['admin.providers.saved']({ name: providerName(settings.provider) });
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'save_provider'));
		}
	}

	async function remove(): Promise<string | null> {
		const target = editing;
		if (!target) return null;
		notice = '';
		try {
			await deleteProvider(target.provider);
			providers = providers.filter((item) => item.provider !== target.provider);
			notice = m['admin.providers.deleted']({ name: providerName(target.provider) });
			return null;
		} catch (cause) {
			return translate(adminErrorKey(cause, 'delete_provider'));
		}
	}
</script>

<svelte:head>
	<title>{m['admin.providers.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="providers-heading">
	<h1 id="providers-heading" class="sr-only">{m['admin.providers.title']()}</h1>

	{#if creating}
		<ProviderDialog open mode="create" catalog={available} onclose={() => (creating = false)} oncreate={create} />
	{:else if editing}
		<ProviderDialog open mode="edit" settings={editing} onclose={() => (editing = null)} onupdate={update} ondelete={remove} />
	{/if}

	{#if notice}<p class="rounded-md border border-green-200 bg-green-50 p-3 text-sm text-green-800" role="status">{notice}</p>{/if}

	<section class={panelClass} aria-busy={status === 'loading'}>
		<div class="flex flex-wrap items-center gap-2">
			<form role="search" aria-label={m['admin.providers.search']()} class="flex w-full min-w-0 max-w-xs sm:max-w-sm" onsubmit={search}>
				<SearchField
					id="admin-providers-search"
					name="q"
					class="min-w-0 flex-1"
					label={m['admin.providers.search']()}
					buttonLabel={m['admin.providers.search']()}
					placeholder={m['admin.providers.search_placeholder']()}
					bind:value={query}
					disabled={busy}
				/>
			</form>
			<div class="ml-auto flex items-center gap-2">
				<button
					type="button"
					class="inline-flex size-9 shrink-0 items-center justify-center rounded-md text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring"
					aria-label={m['admin.providers.title']()}
					title={m['admin.providers.title']()}
					aria-expanded={showHelp}
					aria-controls="providers-help"
					onclick={() => (showHelp = !showHelp)}
				>
					<Icon name="info" class={controlIconClass} />
				</button>
				<button
					type="button"
					class={primaryIconControlClass}
					aria-label={m['admin.providers.add']()}
					title={available.length === 0 ? m['admin.providers.none_available']() : m['admin.providers.add']()}
					disabled={busy || status !== 'ready' || available.length === 0}
					onclick={() => (creating = true)}
				>
					<Icon name="plus" class={controlIconClass} />
				</button>
			</div>
		</div>
		{#if showHelp}
			<div id="providers-help" class="space-y-2 rounded-lg border border-slate-200 bg-slate-50 p-4 text-sm text-slate-700">
				<p>{m['admin.providers.description']()}</p>
				<p>{m['admin.providers.list_hint']()}</p>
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
										title={m['admin.providers.edit_title']({ name })}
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
