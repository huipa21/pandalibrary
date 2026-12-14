<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onDestroy, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import {
		clearDictionaryCache,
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
		parsePositiveID,
		type DictionaryFieldFailure,
		type DictionaryProviderDraft,
		type DictionaryProviderState
	} from '#lib/admin/form.js';
	import type { DictionaryProvider, DictionaryProviderPatch } from '#lib/admin/types.js';
	import {
		dangerButton,
		focusRing,
		inputClass,
		linkClass,
		panelClass,
		primaryButton,
		secondaryButton,
		smallSecondaryButton
	} from '#lib/admin/ui.js';
	import { formatDate } from '#lib/bookview/format.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import { controlIconClass, iconControlClass } from '#lib/catalog/filter-styles.js';
	import type { DictionaryDirection, DictionaryLanguage, DictionaryStatus } from '#lib/dictionary/types.js';
	import { translate } from '#lib/paging/translate.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import AdminAlert from '#lib/admin/AdminAlert.svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';

	type Busy = '' | 'save' | 'toggle' | 'remove_key' | 'delete' | 'test' | 'clear_cache';
	type TestState =
		| { kind: 'idle' }
		| { kind: 'testing' }
		| { kind: 'ok'; status?: DictionaryStatus }
		| { kind: 'error'; message: string };
	type FieldError = { field: DictionaryFieldFailure['field']; message: string };

	const languageName: Record<DictionaryLanguage, () => string> = {
		en: () => m['admin.dictionaries.language.en'](),
		zh: () => m['admin.dictionaries.language.zh'](),
		ja: () => m['admin.dictionaries.language.ja']()
	};

	let status = $state<'loading' | 'ready' | 'error' | 'not_found'>('loading');
	let provider = $state<DictionaryProvider | null>(null);
	let draft = $state<DictionaryProviderDraft>(dictionaryProviderDraft());
	let busy = $state<Busy>('');
	let error = $state('');
	let fieldError = $state<FieldError | null>(null);
	let test = $state<TestState>({ kind: 'idle' });
	let showKey = $state(false);
	let loadError = $state<unknown>(null);
	let keyInput = $state<HTMLInputElement | null>(null);
	let controller: AbortController | null = null;
	let requestVersion = 0;

	const currentID = $derived(page.params.id ?? '');
	const patchResult = $derived(
		provider
			? buildDictionaryProviderPatch(provider, draft)
			: ({ ok: false, field: 'form', error: 'no_changes' } as const)
	);
	const canSave = $derived(patchResult.ok && !busy);
	const canToggle = $derived(provider !== null && (provider.enabled || provider.verified));
	const providerState = $derived(provider ? dictionaryProviderState(provider) : 'disabled');
	const scopeText = $derived(provider ? directionText(provider.directions, provider.preset) : '');

	$effect(() => {
		const id = currentID;
		untrack(() => void load(id));
	});

	onDestroy(() => {
		requestVersion += 1;
		controller?.abort();
	});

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

	function stateLabel(value: DictionaryProviderState): string {
		return m[`admin.dictionaries.status.${value}`]();
	}

	function stateClass(value: DictionaryProviderState): string {
		if (value === 'enabled') return 'border-green-200 bg-green-50 text-green-800';
		if (value === 'disabled') return 'border-slate-200 bg-slate-100 text-slate-700';
		return 'border-amber-200 bg-amber-50 text-amber-900';
	}

	function fieldMessage(field: FieldError['field']): string {
		return fieldError?.field === field ? fieldError.message : '';
	}

	function failure(result: DictionaryFieldFailure): FieldError {
		return { field: result.field, message: translate(dictionaryFieldErrorKey(result.error)) };
	}

	function resetMessages() {
		error = '';
		fieldError = null;
	}

	function clearField(field: FieldError['field']) {
		error = '';
		if (fieldError?.field === field) fieldError = null;
		if (field === 'api_key' || field === 'base_url') test = { kind: 'idle' };
	}

	function configuredDate(value: string): string {
		try {
			return formatDate(value, getLocale());
		} catch {
			return '';
		}
	}

	function directionLabel(direction: DictionaryDirection): string {
		return m['admin.dictionaries.test_direction']({
			from: direction.from,
			to: direction.to,
			sources: direction.sources.join(', ')
		});
	}

	function focusKey() {
		keyInput?.focus();
	}

	async function load(rawID: string) {
		const request = ++requestVersion;
		controller?.abort();
		const current = new AbortController();
		controller = current;
		status = 'loading';
		provider = null;
		draft = dictionaryProviderDraft();
		busy = '';
		error = '';
		fieldError = null;
		test = { kind: 'idle' };
		showKey = false;
		loadError = null;

		const id = parsePositiveID(rawID);
		if (id === null) {
			status = 'not_found';
			return;
		}
		try {
			const list = await listDictionaryProviders(current.signal);
			if (request !== requestVersion) return;
			const found = list.providers.find((item) => item.id === id) ?? null;
			if (!found) {
				status = 'not_found';
				return;
			}
			provider = found;
			draft = dictionaryProviderDraft(found);
			status = 'ready';
		} catch (cause) {
			if (request !== requestVersion) return;
			loadError = cause;
			error = translate(adminErrorKey(cause, 'load'));
			status = 'error';
		}
	}

	async function apply(patch: DictionaryProviderPatch, kind: Busy, keepDraft = false): Promise<boolean> {
		if (!provider) return false;
		const id = provider.id;
		const request = requestVersion;
		busy = kind;
		try {
			const updated = await updateDictionaryProvider(id, patch);
			if (request !== requestVersion) return false;
			provider = updated;
			draft = keepDraft ? { ...draft, apiKey: '' } : dictionaryProviderDraft(updated);
			showKey = false;
			if (patch.api_key !== undefined || patch.base_url !== undefined || !updated.verified) {
				test = { kind: 'idle' };
			}
			return true;
		} catch (cause) {
			if (request === requestVersion) error = translate(adminErrorKey(cause, 'save_dictionary'));
			return false;
		} finally {
			if (request === requestVersion) busy = '';
		}
	}

	function submit(event: SubmitEvent) {
		event.preventDefault();
		if (!busy && patchResult.ok) void save();
	}

	async function save() {
		if (!provider || busy) return;
		resetMessages();
		if (!patchResult.ok) {
			fieldError = failure(patchResult);
			return;
		}
		if (await apply(patchResult.patch, 'save')) {
			pushToast({ kind: 'success', message: m['admin.dictionaries.saved']() });
		}
	}

	async function toggle() {
		if (!provider || busy) return;
		resetMessages();
		if (!provider.enabled) {
			const state = dictionaryProviderState(provider);
			if (state === 'needs_key') {
				error = translate(dictionaryFieldErrorKey('api_key_required'));
				return;
			}
			if (state === 'needs_config') {
				error = m['admin.dictionaries.error.missing_config']();
				return;
			}
			if (state === 'needs_test') {
				error = m['admin.dictionaries.error.enable_requires_test']();
				return;
			}
		}
		if (await apply({ enabled: !provider.enabled }, 'toggle', true)) {
			pushToast({ kind: 'success', message: m['admin.dictionaries.saved']() });
		}
	}

	async function removeKey() {
		if (!provider || busy) return;
		resetMessages();
		if (!await confirmAction(m['admin.dictionaries.remove_key_confirm']({ name: provider.name }))) return;
		if (await apply({ api_key: null }, 'remove_key', true)) {
			pushToast({ kind: 'success', message: m['admin.dictionaries.saved']() });
		}
	}

	async function runTest() {
		if (!provider || busy) return;
		resetMessages();
		const id = provider.id;
		const request = requestVersion;
		busy = 'test';
		test = { kind: 'testing' };
		try {
			const result = await testDictionaryProvider(id);
			if (request !== requestVersion) return;
			test = { kind: 'ok', status: result };
			provider = { ...provider, directions: result.directions, verified: true };
		} catch (cause) {
			if (request === requestVersion) {
				test = { kind: 'error', message: translate(adminErrorKey(cause, 'test_dictionary')) };
			}
		} finally {
			if (request === requestVersion) busy = '';
		}
	}

	async function clearCache() {
		if (busy) return;
		resetMessages();
		if (!await confirmAction(m['admin.dictionaries.clear_cache_confirm']())) return;
		const request = requestVersion;
		busy = 'clear_cache';
		try {
			const deleted = await clearDictionaryCache();
			if (request !== requestVersion) return;
			if (provider) provider = { ...provider, cached_words: 0 };
			pushToast({ kind: 'success', message: m['admin.dictionaries.cache_cleared']({ count: deleted }) });
		} catch (cause) {
			if (request === requestVersion) error = translate(adminErrorKey(cause, 'clear_dictionary_cache'));
		} finally {
			if (request === requestVersion) busy = '';
		}
	}

	async function remove() {
		if (!provider || busy) return;
		resetMessages();
		if (!await confirmAction(m['admin.dictionaries.delete_confirm']({ name: provider.name }))) return;
		const id = provider.id;
		const request = requestVersion;
		busy = 'delete';
		try {
			await deleteDictionaryProvider(id);
			if (request !== requestVersion) return;
			pushToast({ kind: 'success', message: m['admin.dictionaries.deleted']() });
			await goto('/admin/dictionaries');
		} catch (cause) {
			if (request === requestVersion) error = translate(adminErrorKey(cause, 'delete_dictionary'));
		} finally {
			if (request === requestVersion) busy = '';
		}
	}
</script>

<svelte:head>
	<title>{m['admin.dictionaries.detail_title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-8" aria-labelledby="dictionary-detail-heading">
	<h1 id="dictionary-detail-heading" class="sr-only">{m['admin.dictionaries.detail_title']()}</h1>

	<section class={panelClass} aria-busy={status === 'loading'}>
		{#if status === 'error'}
			<div class="mb-4">
				<a class={`inline-flex items-center gap-1.5 text-sm ${linkClass}`} href="/admin/dictionaries">
					<Icon name="arrow-left" class="size-4" />
					{m['admin.dictionaries.title']()}
				</a>
			</div>
			<AdminAlert message={error} error={loadError} onretry={() => void load(currentID)} />
		{:else if status === 'loading'}
			<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.dictionaries.loading']()}</p>
		{:else if status === 'not_found'}
			<div class="mb-4">
				<a class={`inline-flex items-center gap-1.5 text-sm ${linkClass}`} href="/admin/dictionaries">
					<Icon name="arrow-left" class="size-4" />
					{m['admin.dictionaries.title']()}
				</a>
			</div>
			<AppMessage kind="error" inline message={m['admin.dictionaries.not_found']()} />
		{:else if provider}
			<form onsubmit={submit} novalidate>
				<div class="flex flex-wrap items-start justify-between gap-4">
					<div class="flex min-w-0 flex-wrap items-center gap-3">
						<a class={`inline-flex items-center gap-1.5 text-sm ${linkClass}`} href="/admin/dictionaries">
							<Icon name="arrow-left" class="size-4" />
							{m['admin.dictionaries.title']()}
						</a>
						<h2 class="min-w-0 truncate text-xl font-semibold">{provider.name}</h2>
						<span class={`inline-block rounded-full border px-2 py-0.5 text-xs font-medium ${stateClass(providerState)}`}>
							{stateLabel(providerState)}
						</span>
					</div>
					<div class="flex flex-wrap items-center gap-3">
						<button
							type="button"
							role="switch"
							aria-checked={provider.enabled}
							aria-label={m['admin.dictionaries.status_switch']()}
							disabled={!canToggle || busy !== ''}
							onclick={toggle}
							class={`inline-flex h-5 w-9 items-center rounded-full border px-0.5 transition-colors disabled:opacity-60 ${focusRing} ${provider.enabled ? 'border-green-300 bg-green-600' : 'border-slate-300 bg-slate-200'}`}
						>
							<span
								class={`size-4 rounded-full bg-white shadow ${provider.enabled ? 'translate-x-4' : ''}`}
								aria-hidden="true"
							></span>
						</button>
						<button
							type="submit"
							class={primaryButton}
							disabled={!canSave}
						>{busy === 'save' ? m['admin.dictionaries.saving']() : m['admin.dictionaries.save']()}</button>
					</div>
				</div>

				{#if error}
					<AppMessage kind="error" inline message={error} />
				{/if}

				<div class="mt-5 border-t border-slate-200 pt-5">
					<h3 class="text-base font-semibold">{m['admin.dictionaries.section.overview']()}</h3>
					<dl class="mt-3 grid gap-x-6 gap-y-4 sm:grid-cols-2">
						<div class="min-w-0 space-y-1">
							<dt class="text-sm font-medium">{m['admin.dictionaries.name']()}</dt>
							<dd class="min-w-0">
								{#if provider.preset}
									<span class="text-sm text-slate-700">{draft.name}</span>
								{:else}
									<input
										class={inputClass}
										type="text"
										autocomplete="off"
										aria-label={m['admin.dictionaries.name']()}
										aria-invalid={fieldMessage('name') ? 'true' : undefined}
										aria-describedby={fieldMessage('name') ? 'dictionary-detail-name-error' : undefined}
										disabled={busy !== ''}
										bind:value={draft.name}
										oninput={() => clearField('name')}
									/>
								{/if}
								{#if fieldMessage('name')}
									<div id="dictionary-detail-name-error">
										<AppMessage kind="error" inline message={fieldMessage('name')} />
									</div>
								{/if}
							</dd>
						</div>
						<div class="min-w-0 space-y-1">
							<dt class="text-sm font-medium">{m['admin.dictionaries.scope_label']()}</dt>
							<dd class="text-sm text-slate-700">{scopeText}</dd>
						</div>
						<div class="min-w-0 space-y-1 sm:col-span-2">
							<dt class="text-sm font-medium">{m['admin.dictionaries.cached_words_label']()}</dt>
							<dd class="flex flex-wrap items-center gap-3">
								<span class="text-sm text-slate-700 tabular-nums">
									{m['admin.dictionaries.cached_words']({ count: provider.cached_words })}
								</span>
								<button
									type="button"
									class={smallSecondaryButton}
									disabled={busy !== ''}
									onclick={() => void clearCache()}
								>
									{busy === 'clear_cache' ? m['admin.dictionaries.clearing_cache']() : m['admin.dictionaries.clear_cache']()}
								</button>
							</dd>
						</div>
					</dl>
				</div>

				<div class="mt-5 border-t border-slate-200 pt-5">
					<h3 class="text-base font-semibold">{m['admin.dictionaries.section.connection']()}</h3>
					<div class="mt-3 space-y-4">
						{#if !provider.preset}
							<div class="min-w-0 space-y-1">
								<label class="text-sm font-medium" for="dictionary-detail-base-url">{m['admin.dictionaries.base_url']()}</label>
								<input
									id="dictionary-detail-base-url"
									class={`${inputClass} w-full`}
									type="url"
									autocomplete="off"
									spellcheck="false"
									aria-label={m['admin.dictionaries.base_url']()}
									aria-invalid={fieldMessage('base_url') ? 'true' : undefined}
									aria-describedby={`dictionary-detail-base-url-hint${fieldMessage('base_url') ? ' dictionary-detail-base-url-error' : ''}`}
									disabled={busy !== ''}
									bind:value={draft.baseURL}
									oninput={() => clearField('base_url')}
								/>
								<p id="dictionary-detail-base-url-hint" class="text-xs text-slate-500">{m['admin.dictionaries.base_url_hint']()}</p>
								{#if fieldMessage('base_url')}
									<div id="dictionary-detail-base-url-error">
										<AppMessage kind="error" inline message={fieldMessage('base_url')} />
									</div>
								{/if}
							</div>
						{:else if provider.signup_url}
							<p class="text-sm">
								<a class={linkClass} href={provider.signup_url} target="_blank" rel="noopener noreferrer">
									{m['admin.dictionaries.signup']()}<span class="sr-only"> {m['admin.dictionaries.new_tab']()}</span>
								</a>
							</p>
						{/if}

						<div class="min-w-0 space-y-2">
							<span class="text-sm font-medium">{m['admin.dictionaries.api_key']()}</span>
							<div class="flex flex-wrap items-start gap-2">
								<input
									bind:this={keyInput}
									class={`${inputClass} min-w-0 flex-1 font-mono`}
									type={showKey ? 'text' : 'password'}
									autocomplete="new-password"
									spellcheck="false"
									placeholder={m['admin.dictionaries.api_key_placeholder']()}
									aria-label={m['admin.dictionaries.api_key']()}
									aria-invalid={fieldMessage('api_key') ? 'true' : undefined}
									aria-describedby={`dictionary-detail-key-hint${fieldMessage('api_key') ? ' dictionary-detail-key-error' : ''}`}
									disabled={busy !== ''}
									bind:value={draft.apiKey}
									oninput={() => clearField('api_key')}
								/>
								<button
									type="button"
									class={iconControlClass}
									aria-label={showKey ? m['admin.dictionaries.hide']() : m['admin.dictionaries.show']()}
									title={showKey ? m['admin.dictionaries.hide']() : m['admin.dictionaries.show']()}
									disabled={busy !== ''}
									onclick={() => (showKey = !showKey)}
								>
									<Icon name={showKey ? 'eye-off' : 'eye'} class={controlIconClass} />
								</button>
							</div>
							{#if provider.has_api_key}
								<p class="text-sm text-slate-600">
									{m['admin.dictionaries.api_key_configured']({ date: configuredDate(provider.updated_at) })}
								</p>
								<div class="flex flex-wrap gap-2">
									<button type="button" class={smallSecondaryButton} disabled={busy !== ''} onclick={focusKey}>
										{m['admin.dictionaries.replace_key']()}
									</button>
									<button type="button" class={smallSecondaryButton} disabled={busy !== ''} onclick={() => void removeKey()}>
										{m['admin.dictionaries.remove_key']()}
									</button>
								</div>
							{/if}
							<p id="dictionary-detail-key-hint" class="text-xs text-slate-500">
								{provider.preset ? m['admin.dictionaries.api_key_hint']() : m['admin.dictionaries.api_key_optional_hint']()}
							</p>
							{#if fieldMessage('api_key')}
								<div id="dictionary-detail-key-error">
									<AppMessage kind="error" inline message={fieldMessage('api_key')} />
								</div>
							{/if}
						</div>

						{#if test.kind === 'ok'}
							<div class="space-y-2">
								<AppMessage
									kind="success"
									inline
									message={m['admin.dictionaries.test_ok']({ count: test.status?.sources.length ?? 0 })}
								/>
								{#if !test.status?.directions.length}
									<p class="text-sm text-slate-600">{m['admin.dictionaries.test_no_directions']()}</p>
								{:else}
									<ul class="list-disc space-y-1 pl-5 text-sm text-slate-700">
										{#each test.status.directions as direction (`${direction.from}-${direction.to}`)}
											<li>{directionLabel(direction)}</li>
										{/each}
									</ul>
								{/if}
							</div>
						{:else if test.kind === 'error'}
							<AppMessage kind="error" inline message={test.message} />
						{/if}

						<div>
							<button
								type="button"
								class={secondaryButton}
								disabled={busy !== ''}
								onclick={() => void runTest()}
							>
								{busy === 'test' ? m['admin.dictionaries.testing']() : m['admin.dictionaries.test_connection']()}
							</button>
						</div>
					</div>
				</div>

				<div class="mt-5 border-t border-slate-200 pt-5">
					<h3 class="text-base font-semibold">{m['admin.dictionaries.section.behavior']()}</h3>
					<div class="mt-3 min-w-0 space-y-1">
						<label class="text-sm font-medium" for="dictionary-detail-priority">{m['admin.dictionaries.priority']()}</label>
						<input
							id="dictionary-detail-priority"
							class={`${inputClass} sm:max-w-40`}
							type="text"
							inputmode="numeric"
							autocomplete="off"
							aria-label={m['admin.dictionaries.priority']()}
							aria-invalid={fieldMessage('priority') ? 'true' : undefined}
							aria-describedby={`dictionary-detail-priority-hint${fieldMessage('priority') ? ' dictionary-detail-priority-error' : ''}`}
							disabled={busy !== ''}
							bind:value={draft.priority}
							oninput={() => clearField('priority')}
						/>
						<p id="dictionary-detail-priority-hint" class="text-xs text-slate-500">{m['admin.dictionaries.priority_hint']()}</p>
						{#if fieldMessage('priority')}
							<div id="dictionary-detail-priority-error">
								<AppMessage kind="error" inline message={fieldMessage('priority')} />
							</div>
						{/if}
					</div>
				</div>
			</form>

			<div class="mt-5 border-t border-slate-200 pt-5">
				<h3 class="text-base font-semibold">{m['admin.dictionaries.section.danger']()}</h3>
				<div class="mt-3 flex flex-wrap items-center gap-3">
					<p class="text-sm text-slate-600">{m['admin.dictionaries.delete_hint']()}</p>
					<button type="button" class={dangerButton} disabled={busy !== ''} onclick={() => void remove()}>
						{m['admin.dictionaries.delete_provider']()}
					</button>
				</div>
			</div>
		{/if}
	</section>
</section>
