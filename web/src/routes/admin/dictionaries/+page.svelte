<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import DictionaryProviderDialog from '#lib/admin/DictionaryProviderDialog.svelte';
	import Icon from '#lib/bookview/Icon.svelte';
	import {
		clearDictionaryCache,
		createDictionaryProvider,
		deleteDictionaryProvider,
		listDictionaryProviders,
		testDictionaryProvider,
		updateDictionaryProvider
	} from '#lib/admin/api.js';
	import {
		adminErrorKey,
		buildDictionaryProviderPatch,
		dictionaryFieldErrorKey,
		dictionaryProviderDraft,
		dictionaryProviderState,
		type DictionaryFieldFailure,
		type DictionaryProviderDraft,
		type DictionaryProviderState
	} from '#lib/admin/form.js';
	import type {
		DictionaryProvider,
		DictionaryProviderCatalogEntry,
		DictionaryProviderPatch
	} from '#lib/admin/types.js';
	import { controlIconClass } from '#lib/catalog/filter-styles.js';
	import { focusRing, panelClass } from '#lib/admin/ui.js';
	import type { DictionaryDirection, DictionaryLanguage, DictionaryStatus } from '#lib/dictionary/types.js';
	import { translate } from '#lib/paging/translate.js';
	import SearchField from '#lib/search/SearchField.svelte';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	type TestState = { kind: 'idle' } | { kind: 'testing' } | { kind: 'ok'; status: DictionaryStatus } | { kind: 'error'; message: string };
	type FieldError = { field: DictionaryFieldFailure['field']; message: string };
	type Row = {
		provider: DictionaryProvider;
		draft: DictionaryProviderDraft;
		busy: '' | 'save' | 'toggle' | 'remove_key' | 'delete';
		error: string;
		fieldError: FieldError | null;
		test: TestState;
	};
	type DisplayRow =
		| { key: string; kind: 'configured'; row: Row }
		| { key: string; kind: 'available'; entry: DictionaryProviderCatalogEntry };

	const languageName: Record<DictionaryLanguage, () => string> = {
		en: () => m['admin.dictionaries.language.en'](),
		zh: () => m['admin.dictionaries.language.zh'](),
		ja: () => m['admin.dictionaries.language.ja']()
	};

	let status = $state<'loading' | 'ready' | 'error'>('loading');
	let loadError = $state<unknown>(null);
	let rows = $state<Row[]>([]);
	let catalog = $state<DictionaryProviderCatalogEntry[]>([]);
	let clearing = $state(false);
	let cacheError = $state('');
	let addingKind = $state('');
	let actionError = $state('');
	let editingID = $state<number | null>(null);
	// Success receipts of actions that keep the dialog open are anchored inside it: the modal's
	// top layer hides the floating toast region.
	let dialogNotice = $state('');
	let query = $state('');
	let activeQuery = $state('');
	let showHelp = $state(false);
	let controller: AbortController | null = null;

	const orderedRows = $derived.by(() =>
		rows.toSorted((a, b) => stateRank(a.provider) - stateRank(b.provider) || a.provider.priority - b.provider.priority || a.provider.name.localeCompare(b.provider.name))
	);
	const configuredKinds = $derived(new Set(rows.map((row) => row.provider.kind)));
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
			.filter((row) => matches([row.provider.name, row.provider.kind, scopeText(row.provider)]))
			.map((row) => ({ key: `provider-${row.provider.id}`, kind: 'configured', row }));
		const available: DisplayRow[] = availableEntries
			.filter((entry) => matches([entry.name, entry.kind, catalogScopeText(entry)]))
			.map((entry) => ({ key: `catalog-${entry.kind}`, kind: 'available', entry }));
		return [...configured, ...available];
	});
	const editingRow = $derived(rows.find((row) => row.provider.id === editingID) ?? null);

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

	function toRow(provider: DictionaryProvider): Row {
		return { provider, draft: dictionaryProviderDraft(provider), busy: '', error: '', fieldError: null, test: { kind: 'idle' } };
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
			rows = loaded.providers.map(toRow);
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

	function edited(row: Row) {
		row.error = '';
		row.fieldError = null;
		dialogNotice = '';
	}

	function fieldMessage(row: Row, field: FieldError['field']): string {
		return row.fieldError?.field === field ? row.fieldError.message : '';
	}

	function failure(result: DictionaryFieldFailure): FieldError {
		return { field: result.field, message: translate(dictionaryFieldErrorKey(result.error)) };
	}

	async function apply(row: Row, busy: Row['busy'], patch: DictionaryProviderPatch, keepDraft = false): Promise<boolean> {
		row.busy = busy;
		try {
			const updated = await updateDictionaryProvider(row.provider.id, patch);
			const draft = row.draft;
			row.provider = updated;
			row.draft = keepDraft ? { ...draft, apiKey: '' } : dictionaryProviderDraft(updated);
			if (patch.api_key !== undefined || patch.base_url !== undefined || !updated.verified) row.test = { kind: 'idle' };
			return true;
		} catch (cause) {
			row.error = translate(adminErrorKey(cause, 'save_dictionary'));
			return false;
		} finally {
			row.busy = '';
		}
	}

	async function save(row: Row): Promise<boolean> {
		if (row.busy) return false;
		edited(row);
		const result = buildDictionaryProviderPatch(row.provider, row.draft);
		if (!result.ok) {
			row.fieldError = failure(result);
			return false;
		}
		const saved = await apply(row, 'save', result.patch);
		if (saved) pushToast({ kind: 'success', message: m['admin.dictionaries.saved']() });
		return saved;
	}

	async function toggle(row: Row) {
		if (row.busy) return;
		edited(row);
		if (!row.provider.enabled) {
			const state = dictionaryProviderState(row.provider);
			if (state === 'needs_key') {
				row.error = translate(dictionaryFieldErrorKey('api_key_required'));
				return;
			}
			if (state === 'needs_config') {
				row.error = m['admin.dictionaries.error.missing_config']();
				return;
			}
			if (state === 'needs_test') {
				row.error = m['admin.dictionaries.error.enable_requires_test']();
				return;
			}
		}
		if (await apply(row, 'toggle', { enabled: !row.provider.enabled }, true)) dialogNotice = m['admin.dictionaries.saved']();
	}

	async function removeKey(row: Row) {
		if (row.busy) return;
		edited(row);
		if (!await confirmAction(m['admin.dictionaries.remove_key_confirm']({ name: row.provider.name }))) return;
		if (await apply(row, 'remove_key', { api_key: null }, true)) dialogNotice = m['admin.dictionaries.saved']();
	}

	async function remove(row: Row) {
		if (row.busy) return;
		edited(row);
		if (!await confirmAction(m['admin.dictionaries.delete_confirm']({ name: row.provider.name }))) return;
		row.busy = 'delete';
		try {
			await deleteDictionaryProvider(row.provider.id);
			rows = rows.filter((candidate) => candidate.provider.id !== row.provider.id);
			if (editingID === row.provider.id) editingID = null;
			pushToast({ kind: 'success', message: m['admin.dictionaries.deleted']() });
		} catch (cause) {
			row.error = translate(adminErrorKey(cause, 'delete_dictionary'));
			row.busy = '';
		}
	}

	async function runTest(row: Row) {
		if (row.test.kind === 'testing') return;
		edited(row);
		row.test = { kind: 'testing' };
		try {
			const result = await testDictionaryProvider(row.provider.id);
			row.test = { kind: 'ok', status: result };
			row.provider = { ...row.provider, directions: result.directions, verified: true };
		} catch (cause) {
			row.test = { kind: 'error', message: translate(adminErrorKey(cause, 'test_dictionary')) };
		}
	}

	function edit(row: Row) {
		row.error = '';
		row.fieldError = null;
		row.test = { kind: 'idle' };
		dialogNotice = '';
		editingID = row.provider.id;
	}

	async function addAvailable(entry: DictionaryProviderCatalogEntry) {
		if (addingKind) return;
		dialogNotice = '';
		cacheError = '';
		actionError = '';
		addingKind = entry.kind;
		try {
			const created = await createDictionaryProvider({ kind: entry.kind, priority: entry.default_priority });
			rows = [...rows, toRow(created)];
			editingID = created.id;
			dialogNotice = m['admin.dictionaries.added']();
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
			rows = rows.map((row) => ({ ...row, provider: { ...row.provider, cached_words: 0 } }));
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
					buttonLabel={m['admin.dictionaries.search']()}
					placeholder={m['admin.dictionaries.search_placeholder']()}
					bind:value={query}
					disabled={status !== 'ready'}
				/>
			</form>
			<div class="ml-auto flex items-center gap-2">
				<button
					type="button"
					class="inline-flex size-9 shrink-0 items-center justify-center rounded-md text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring"
					aria-label={m['admin.dictionaries.title']()}
					title={m['admin.dictionaries.title']()}
					aria-expanded={showHelp}
					aria-controls="dictionaries-help"
					onclick={() => (showHelp = !showHelp)}
				>
					<Icon name="info" class={controlIconClass} />
				</button>
				<button
					type="button"
					class="inline-flex size-9 shrink-0 items-center justify-center rounded-md text-slate-500 transition-colors hover:bg-red-50 hover:text-red-700 focus-visible:outline-2 focus-visible:outline-offset-2 app-focus-ring disabled:opacity-60"
					aria-label={m['admin.dictionaries.clear_cache']()}
					title={m['admin.dictionaries.clear_cache']()}
					disabled={clearing || status !== 'ready'}
					onclick={clearCache}
				>
					<Icon name={clearing ? 'refresh' : 'trash'} class={`${controlIconClass}${clearing ? ' animate-spin motion-reduce:animate-none' : ''}`} />
				</button>
			</div>
		</div>

		{#if showHelp}
			<div id="dictionaries-help" class="space-y-2 rounded-lg border border-slate-200 bg-slate-50 p-4 text-sm text-slate-700">
				<p>{m['admin.dictionaries.description']()}</p>
				<p>{m['admin.dictionaries.list_hint']()}</p>
				<p>{m['admin.dictionaries.cache_description']()}</p>
			</div>
		{/if}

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
								{@const row = item.row}
								{@const provider = row.provider}
								{@const state = dictionaryProviderState(provider)}
								<tr class="border-b border-slate-100 hover:bg-slate-50">
									<td class="py-2 pr-4">
										<button
											type="button"
											class={`rounded-sm text-left font-medium underline-offset-4 hover:underline disabled:opacity-60 ${focusRing}`}
											disabled={addingKind !== ''}
											onclick={() => edit(row)}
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

{#if editingRow}
	{@const row = editingRow}
	<DictionaryProviderDialog
		open
		{row}
		scope={scopeText(row.provider)}
		notice={dialogNotice}
		onnoticedismiss={() => dialogNotice = ''}
		onclose={() => (editingID = null)}
		onsave={() => save(row)}
		ontoggle={() => toggle(row)}
		onremovekey={() => void removeKey(row)}
		ondelete={() => void remove(row)}
		ontest={() => void runTest(row)}
		onchange={() => edited(row)}
	/>
{/if}
