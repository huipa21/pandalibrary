<script lang="ts">
	import { goto } from '$app/navigation';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import { clearDictionaryCache, createDictionaryProvider, listDictionaryProviders } from '#lib/admin/api.js';
	import { adminErrorKey, dictionaryProviderState, type DictionaryProviderState } from '#lib/admin/form.js';
	import type { DictionaryProvider, DictionaryProviderCatalogEntry } from '#lib/admin/types.js';
	import { controlIconClass, helpControlClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import { focusRing, panelClass } from '#lib/admin/ui.js';
	import type { DictionaryDirection, DictionaryLanguage } from '#lib/dictionary/types.js';
	import { translate } from '#lib/paging/translate.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import HelpPopover from '#lib/ui/HelpPopover.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	type DisplayRow =
		| { key: string; kind: 'configured'; provider: DictionaryProvider }
		| { key: string; kind: 'available'; entry: DictionaryProviderCatalogEntry };

	const languageName: Record<DictionaryLanguage, () => string> = {
		en: () => m['admin.dictionaries.language.en'](),
		zh: () => m['admin.dictionaries.language.zh'](),
		ja: () => m['admin.dictionaries.language.ja']()
	};

	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let rows = $state<DictionaryProvider[]>([]);
	let catalog = $state<DictionaryProviderCatalogEntry[]>([]);
	let clearing = $state(false);
	let cacheError = $state('');
	let addingKind = $state('');
	let actionError = $state('');
	let query = $state('');
	let activeQuery = $state('');
	let controller: AbortController | null = null;

	const orderedRows = $derived.by(() =>
		rows.toSorted((a, b) => stateRank(a) - stateRank(b) || a.priority - b.priority || a.name.localeCompare(b.name))
	);
	const configuredKinds = $derived(new Set(rows.map((provider) => provider.kind)));
	// Catalog options stay visible even after a provider is removed, so the list always shows
	// every adapter this server supports.
	const availableEntries = $derived(
		catalog
			.filter((entry) => !configuredKinds.has(entry.kind))
			.sort((a, b) => a.default_priority - b.default_priority || a.name.localeCompare(b.name))
	);
	const visibleRows = $derived.by((): DisplayRow[] => {
		const needle = activeQuery.toLowerCase();
		const matches = (values: string[]) => !needle || values.some((value) => value.toLowerCase().includes(needle));
		const configured: DisplayRow[] = orderedRows
			.filter((provider) => matches([provider.name, provider.kind, scopeText(provider)]))
			.map((provider) => ({ key: `provider-${provider.id}`, kind: 'configured', provider }));
		const available: DisplayRow[] = availableEntries
			.filter((entry) => matches([entry.name, entry.kind, catalogScopeText(entry)]))
			.map((entry) => ({ key: `catalog-${entry.kind}`, kind: 'available', entry }));
		return [...configured, ...available];
	});

	onMount(() => void load());
	onDestroy(() => controller?.abort());

	function stateRank(provider: DictionaryProvider): number {
		return { enabled: 0, needs_test: 1, needs_key: 2, needs_config: 2, disabled: 3 }[dictionaryProviderState(provider)];
	}

	function stateLabel(state: DictionaryProviderState): string {
		return m[`admin.dictionaries.status.${state}`]();
	}

	function stateClass(state: DictionaryProviderState): string {
		if (state === 'enabled') return 'border-green-200 bg-green-50 text-green-800';
		if (state === 'disabled') return 'border-slate-200 bg-slate-100 text-slate-700';
		return 'border-amber-200 bg-amber-50 text-amber-900';
	}

	function directionText(directions: readonly DictionaryDirection[], preset: boolean): string {
		if (!directions.length) {
			return preset ? m['admin.dictionaries.direction_en_en']() : m['admin.dictionaries.scope_unknown']();
		}
		return directions
			.map((direction) => m['admin.dictionaries.scope_pair']({
				from: languageName[direction.from](),
				to: languageName[direction.to]()
			}))
			.join(', ');
	}

	function scopeText(provider: DictionaryProvider): string {
		return directionText(provider.directions, provider.preset);
	}

	function catalogScopeText(entry: DictionaryProviderCatalogEntry): string {
		return directionText(entry.directions, entry.preset);
	}

	function keyText(provider: DictionaryProvider): string {
		if (provider.has_api_key) return m['admin.dictionaries.key_stored']();
		return provider.kind === 'custom' ? m['admin.dictionaries.key_optional']() : m['admin.dictionaries.key_missing']();
	}

	function catalogKeyText(entry: DictionaryProviderCatalogEntry): string {
		return entry.requires_api_key ? m['admin.dictionaries.key_missing']() : m['admin.dictionaries.key_optional']();
	}

	async function load() {
		controller?.abort();
		const current = new AbortController();
		controller = current;
		status = 'loading';
		loadError = null;
		try {
			const loaded = await listDictionaryProviders(current.signal);
			if (current.signal.aborted) return;
			rows = loaded.providers;
			catalog = loaded.catalog;
			status = 'ready';
		} catch (cause) {
			if (current.signal.aborted) return;
			loadError = cause;
			status = 'error';
		}
	}

	function search(event: SubmitEvent) {
		event.preventDefault();
		activeQuery = query.trim();
	}

	async function addAvailable(entry: DictionaryProviderCatalogEntry) {
		if (addingKind) return;
		cacheError = '';
		actionError = '';
		addingKind = entry.kind;
		try {
			const created = await createDictionaryProvider({ kind: entry.kind, priority: entry.default_priority });
			pushToast({ kind: 'success', message: m['admin.dictionaries.added']() });
			await goto(`/admin/dictionaries/${created.id}`);
		} catch (cause) {
			actionError = translate(adminErrorKey(cause, 'save_dictionary'));
		} finally {
			addingKind = '';
		}
	}

	async function clearCache() {
		if (clearing) return;
		cacheError = '';
		actionError = '';
		if (!await confirmAction(m['admin.dictionaries.clear_cache_confirm']())) return;
		clearing = true;
		try {
			const deleted = await clearDictionaryCache();
			rows = rows.map((provider) => ({ ...provider, cached_words: 0 }));
			pushToast({ kind: 'success', message: m['admin.dictionaries.cache_cleared']({ count: deleted }) });
		} catch (cause) {
			cacheError = translate(adminErrorKey(cause, 'clear_dictionary_cache'));
		} finally {
			clearing = false;
		}
	}

	function directionLabel(direction: DictionaryDirection): string {
		return m['admin.dictionaries.test_direction']({ from: direction.from, to: direction.to, sources: direction.sources.join(', ') });
	}
</script>

<svelte:head>
	<title>{m['admin.dictionaries.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="dictionaries-heading">
	<h1 id="dictionaries-heading" class="sr-only">{m['admin.dictionaries.title']()}</h1>

	{#if actionError}<AppMessage kind="error" message={actionError} />{/if}
	{#if cacheError}<AppMessage kind="error" message={cacheError} />{/if}

	<section class={panelClass} aria-busy={status === 'loading'}>
		<div class="flex flex-wrap items-center gap-2">
			<form role="search" aria-label={m['admin.dictionaries.search']()} class="flex w-full min-w-0 max-w-xs sm:max-w-sm" onsubmit={search}>
				<SearchField
					id="admin-dictionaries-search"
					name="q"
					class="min-w-0 flex-1"
					label={m['admin.dictionaries.search']()}
					placeholder={m['admin.dictionaries.search_placeholder']()}
					bind:value={query}
					disabled={status !== 'ready'}
					onclear={() => { query = ''; activeQuery = ''; }}
				/>
			</form>
			<div class="ml-auto flex items-center gap-2">
				<HelpPopover popoverId="dictionaries-help" label={m['admin.dictionaries.title']()}>
					{#snippet trigger({ expanded, controls, toggle })}
						<button
							type="button"
							class={helpControlClass}
							aria-label={m['admin.dictionaries.title']()}
							title={m['admin.dictionaries.title']()}
							aria-expanded={expanded}
							aria-controls={controls}
							onclick={toggle}
						>
							<Icon name="info" class={controlIconClass} />
						</button>
					{/snippet}
					<p>{m['admin.dictionaries.description']()}</p>
					<p>{m['admin.dictionaries.list_hint']()}</p>
					<p>{m['admin.dictionaries.cache_description']()}</p>
				</HelpPopover>
				<button
					type="button"
					class={`${iconControlClass} hover:bg-red-50 hover:text-red-700`}
					aria-label={m['admin.dictionaries.clear_cache']()}
					title={m['admin.dictionaries.clear_cache']()}
					disabled={clearing || status !== 'ready'}
					onclick={clearCache}
				>
					<Icon name={clearing ? 'refresh' : 'trash'} class={`${controlIconClass}${clearing ? ' animate-spin motion-reduce:animate-none' : ''}`} />
				</button>
			</div>
			</div>

			{#if status === 'error'}
			<AdminAlert message={translate(adminErrorKey(loadError, 'load'))} error={loadError} onretry={() => void load()} />
		{:else if status === 'loading'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.dictionaries.loading']()}</p>
		{:else if visibleRows.length === 0}
			<p class="text-slate-600">{rows.length === 0 && availableEntries.length === 0 ? m['admin.dictionaries.empty']() : m['admin.dictionaries.no_matches']()}</p>
		{:else}
			<div class="overflow-x-auto">
				<table class="w-full text-left text-sm">
					<thead class="border-b border-slate-200 text-slate-600">
						<tr>
							<th scope="col" class="py-2 pr-4">{m['admin.dictionaries.name_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.dictionaries.status_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.dictionaries.key_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.dictionaries.scope_label']()}</th>
							<th scope="col" class="py-2 pr-4">{m['admin.dictionaries.priority_label']()}</th>
							<th scope="col" class="py-2">{m['admin.dictionaries.cached_words_label']()}</th>
						</tr>
					</thead>
					<tbody>
						{#each visibleRows as item (item.key)}
							{#if item.kind === 'configured'}
								{@const provider = item.provider}
								{@const state = dictionaryProviderState(provider)}
								<tr class="border-b border-slate-100 hover:bg-slate-50">
									<td class="py-2 pr-4">
										<button
											type="button"
											class={`rounded-sm text-left font-medium underline-offset-4 hover:underline disabled:opacity-60 ${focusRing}`}
											disabled={addingKind !== ''}
											onclick={() => goto(`/admin/dictionaries/${provider.id}`)}
										>
											{provider.name}
										</button>
									</td>
									<td class="py-2 pr-4">
										<span class={`inline-block rounded-full border px-2 py-0.5 text-xs font-medium ${stateClass(state)}`}>{stateLabel(state)}</span>
									</td>
									<td class="py-2 pr-4">{keyText(provider)}</td>
									<td class="py-2 pr-4">{scopeText(provider)}</td>
									<td class="py-2 pr-4 tabular-nums">{provider.priority}</td>
									<td class="py-2 tabular-nums">{provider.cached_words}</td>
								</tr>
							{:else}
								{@const entry = item.entry}
								<tr class="border-b border-slate-100 hover:bg-slate-50">
									<td class="py-2 pr-4">
										<button
											type="button"
											class={`inline-flex items-center gap-1.5 rounded-sm text-left font-medium underline-offset-4 hover:underline disabled:opacity-60 ${focusRing}`}
											aria-label={m['admin.dictionaries.add_provider']({ name: entry.name })}
											title={m['admin.dictionaries.add_provider']({ name: entry.name })}
											disabled={addingKind !== ''}
											onclick={() => void addAvailable(entry)}
										>
											{entry.name}
											<Icon name={addingKind === entry.kind ? 'refresh' : 'plus'} class={addingKind === entry.kind ? 'size-3.5 animate-spin motion-reduce:animate-none' : 'size-3.5'} />
										</button>
									</td>
									<td class="py-2 pr-4">
										<span class="inline-block rounded-full border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700">{m['admin.dictionaries.status.available']()}</span>
									</td>
									<td class="py-2 pr-4">{catalogKeyText(entry)}</td>
									<td class="py-2 pr-4">{catalogScopeText(entry)}</td>
									<td class="py-2 pr-4 tabular-nums">{entry.default_priority}</td>
									<td class="py-2 text-slate-400">—</td>
								</tr>
							{/if}
						{/each}
					</tbody>
				</table>
			</div>
		{/if}
	</section>
</section>
