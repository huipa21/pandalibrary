<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy } from 'svelte';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import { getLibrary } from '#lib/catalog/api.js';
	import BookBrowser from '#lib/catalog/BookBrowser.svelte';
	import type { Library } from '#lib/catalog/types.js';
	import { selectedLibrary, selectLibrary } from '#lib/libraries/context.js';

	let library = $state<Library | null>(null);
	let loading = $state(true);
	let error = $state('');
	let requestVersion = 0;

	$effect(() => {
		const id = page.params.id ?? '';
		void loadLibrary(id);
	});

	onDestroy(() => { requestVersion += 1; });

	async function loadLibrary(id: string) {
		const request = ++requestVersion;
		library = null;
		loading = true;
		error = '';
		const parsedID = Number(id);
		if (!Number.isSafeInteger(parsedID) || parsedID < 1) {
			error = m['catalog.error.not_found']();
			loading = false;
			return;
		}
		try {
			selectLibrary(parsedID);
			const loaded = await getLibrary(parsedID);
			if (request !== requestVersion) return;
			library = loaded;
			selectedLibrary.set({ id: loaded.id, name: loaded.name });
		} catch (cause) {
			if (request !== requestVersion) return;
			error = catalogErrorMessage(cause, {
				api: m['catalog.error.api'](),
				connection: m['catalog.error.connection'](),
				notFound: m['catalog.error.not_found']()
			});
		} finally {
			if (request === requestVersion) loading = false;
		}
	}
</script>

<section class="card min-w-0 space-y-5 p-4 sm:p-6" aria-labelledby={library ? 'library-heading' : undefined}>
	{#if error}
		<div class="space-y-4" role="alert">
			<p class="rounded-md border border-red-200 bg-red-50 p-4 text-red-800">{error}</p>
			<button class="underline underline-offset-4 focus-visible:outline-2" onclick={() => loadLibrary(page.params.id ?? '')}>{m['catalog.retry']()}</button>
		</div>
	{:else if loading}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['catalog.loading']()}</p>
	{:else if library}
		<h1 id="library-heading" class="sr-only">{library.name}</h1>
		<header class="flex flex-wrap items-center justify-between gap-4 border-b border-slate-200 pb-4">
			<h2 class="text-xl font-semibold break-words">{library.name}</h2>
		</header>
		<BookBrowser scope={{ library_id: library.id }} showHeading={false} selectionEnabled showCoverSize />
	{/if}
</section>
