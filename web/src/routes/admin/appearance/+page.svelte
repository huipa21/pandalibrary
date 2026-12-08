<script lang="ts">
	import { onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { pushToast } from '#lib/ui/toast.svelte.js';
	import { inputClass, panelClass, primaryButton, secondaryButton } from '#lib/admin/ui.js';
	import {
		DEFAULT_COVER_DEFAULTS,
		coverDefaults,
		fetchCoverDefaults,
		saveCoverDefaults,
		setCoverDefaults,
		type CoverDefaults,
		type ScreenClass
	} from '#lib/catalog/book-cover-defaults.svelte.js';

	type Status = 'loading' | 'ready' | 'error';

	const screens: readonly ScreenClass[] = ['phone', 'tablet', 'small_screen', 'large_screen'];
	const screenLabels: Record<ScreenClass, () => string> = {
		phone: m['admin.appearance.phone'],
		tablet: m['admin.appearance.tablet'],
		small_screen: m['admin.appearance.small_screen'],
		large_screen: m['admin.appearance.large_screen']
	};

	let status = $state<Status>('loading');
	let loadError = $state('');
	let saveError = $state('');
	let saving = $state(false);
	let loadedSettings = $state<CoverDefaults>(cloneDefaults(DEFAULT_COVER_DEFAULTS));
	let draft = $state<CoverDefaults>(cloneDefaults(DEFAULT_COVER_DEFAULTS));

	const current = $derived(cloneDefaults(draft));
	const dirty = $derived(JSON.stringify(current) !== JSON.stringify(loadedSettings));
	const valid = $derived(screens.every((screen) =>
		Number.isInteger(current[screen].size) && current[screen].size >= 100 && current[screen].size <= 280 &&
		Number.isInteger(current[screen].spacing) && current[screen].spacing >= 0 && current[screen].spacing <= 48 &&
		current[screen].spacing % 2 === 0
	));

	onMount(() => {
		void load();
	});

	async function load() {
		status = 'loading';
		loadError = '';
		saveError = '';
		try {
			const fresh = await fetchCoverDefaults();
			setCoverDefaults(fresh);
			apply(coverDefaults);
			status = 'ready';
		} catch (cause) {
			console.error('Could not load cover defaults', cause);
			loadError = m['admin.appearance.load_error']();
			status = 'error';
		}
	}

	function cloneDefaults(defaults: CoverDefaults): CoverDefaults {
		return {
			version: 1,
			phone: { ...defaults.phone },
			tablet: { ...defaults.tablet },
			small_screen: { ...defaults.small_screen },
			large_screen: { ...defaults.large_screen }
		};
	}

	function apply(defaults: CoverDefaults) {
		loadedSettings = cloneDefaults(defaults);
		draft = cloneDefaults(defaults);
	}

	function markDirty() {
		saveError = '';
	}

	function discard() {
		apply(loadedSettings);
		saveError = '';
	}

	async function save() {
		saveError = '';
		if (!valid) {
			saveError = m['admin.appearance.range']();
			return;
		}
		saving = true;
		try {
			const saved = await saveCoverDefaults(current);
			setCoverDefaults(saved);
			apply(saved);
			pushToast({ kind: 'success', message: m['admin.appearance.saved']() });
		} catch (cause) {
			console.error('Could not save cover defaults', cause);
			saveError = m['admin.appearance.save_error']();
		} finally {
			saving = false;
		}
	}

	function previewWidth(value: number): string {
		if (!Number.isFinite(value)) return '120px';
		return `${Math.min(280, Math.max(100, value))}px`;
	}
</script>

<svelte:head>
	<title>{m['admin.appearance.heading']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-6" aria-labelledby="appearance-heading">
	<h1 id="appearance-heading" class="sr-only">{m['admin.appearance.heading']()}</h1>

	{#if saveError}<AppMessage kind="error" inline message={saveError} />{/if}

	{#if status === 'loading'}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['admin.general.loading']()}</p>
	{:else if status === 'error'}
		<AppMessage kind="error" inline message={loadError} action={{ label: m['admin.general.retry'](), onclick: load }} />
	{:else}
		<section class={panelClass} aria-labelledby="appearance-cover-heading">
			<div class="space-y-1">
				<h2 id="appearance-cover-heading" class="text-xl font-semibold">{m['admin.appearance.heading']()}</h2>
				<p class="max-w-3xl text-sm text-slate-600">{m['admin.appearance.description']()}</p>
			</div>

			<p id="appearance-range" class="text-xs text-slate-500">{m['admin.appearance.range']()}</p>

			<div class="grid gap-4 lg:grid-cols-2">
				{#each screens as screen (screen)}
					<div class="space-y-3 rounded-lg border border-slate-200 bg-slate-50 p-4" role="group" aria-labelledby={`appearance-${screen}-heading`}>
						<h3 id={`appearance-${screen}-heading`} class="text-sm font-medium text-slate-700">{screenLabels[screen]()}</h3>
						<div class="flex flex-wrap items-start gap-4">
							<div class="grid flex-1 gap-3 sm:grid-cols-2">
								<label class="block space-y-2 text-sm font-medium" for={`appearance-${screen}-size`}>
									<span>{m['organize.cover_size']()}</span>
									<input
										id={`appearance-${screen}-size`}
										class={`w-full ${inputClass}`}
										type="number"
										min="100"
										max="280"
										step="1"
										aria-describedby="appearance-range"
										bind:value={draft[screen].size}
										oninput={markDirty}
									/>
								</label>
								<label class="block space-y-2 text-sm font-medium" for={`appearance-${screen}-spacing`}>
									<span>{m['organize.spacing']()}</span>
									<input
										id={`appearance-${screen}-spacing`}
										class={`w-full ${inputClass}`}
										type="number"
										min="0"
										max="48"
										step="2"
										aria-describedby="appearance-range"
										bind:value={draft[screen].spacing}
										oninput={markDirty}
									/>
								</label>
							</div>
							<div class="flex flex-col items-center gap-2">
								<div class="aspect-book rounded border border-slate-300 bg-transparent" style={`width: ${previewWidth(draft[screen].size)}`} aria-hidden="true"></div>
								<span class="text-xs text-slate-500">{draft[screen].size} px</span>
							</div>
						</div>
					</div>
				{/each}
			</div>

			<div class="flex flex-wrap items-center gap-3">
				<button type="button" class={primaryButton} disabled={saving || !dirty || !valid} onclick={save}>
					{saving ? m['admin.general.saving']() : m['admin.appearance.save']()}
				</button>
				{#if dirty}
					<button type="button" class={secondaryButton} disabled={saving} onclick={discard}>{m['admin.appearance.discard']()}</button>
					<span class="text-sm text-amber-800" role="status">{m['admin.appearance.unsaved']()}</span>
				{/if}
			</div>
		</section>
	{/if}
</section>
