<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy } from 'svelte';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import { getLibrary, personalShelfInfo } from '#lib/catalog/api.js';
	import BookBrowser from '#lib/catalog/BookBrowser.svelte';
	import type { Library, LibraryBookPermissions } from '#lib/catalog/types.js';
	import { selectedLibrary, selectLibrary } from '#lib/libraries/context.js';
	import PersonalShelfControls from '#lib/personal/PersonalShelfControls.svelte';
	import LibraryUploadButton from '#lib/upload/LibraryUploadButton.svelte';

	let library = $state<Library | null>(null);
	let loading = $state(true);
	let error = $state('');
	let unlocked = $state(false);
	let refreshKey = $state(0);
	let requestVersion = 0;

	const personal = $derived(library?.personal === true);
	const displayName = $derived(personal ? m['catalog.private_shelf.title']() : library?.name ?? '');
	const canEdit = $derived(
		personal || library?.viewer_role === 'owner' || library?.viewer_role === 'editor'
	);
	const permissions = $derived<LibraryBookPermissions>({
		canSelect: canEdit,
		canEdit,
		canDelete: canEdit,
		canMove: canEdit,
		canUpload: personal || library?.can_upload === true,
		canHide: personal
	});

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
		unlocked = false;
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
			if (loaded.personal === true) {
				try {
					const info = await personalShelfInfo();
					if (request !== requestVersion) return;
					library = info.library.personal === true ? info.library : loaded;
					unlocked = info.unlocked;
				} catch (cause) {
					if (request !== requestVersion) return;
					console.error('Could not read the private shelf state', cause);
					library = loaded;
				}
			} else {
				library = loaded;
			}
			if (request !== requestVersion) return;
			// The internal personal-shelf name is never shown; the localized label replaces it.
			selectedLibrary.set({
				id: loaded.id,
				name: loaded.personal === true ? m['catalog.private_shelf.title']() : loaded.name
			});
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

	function refresh() {
		refreshKey += 1;
	}
</script>

{#snippet shelfControls()}
	{#if library}
	<div class="flex min-w-0 flex-wrap items-center gap-1.5">
		{#if personal}
			<PersonalShelfControls
				libraryId={library.id}
				{unlocked}
				onunlocked={() => { unlocked = true; refresh(); }}
				onlocked={() => { unlocked = false; refresh(); }}
				onuploaded={refresh}
			/>
		{:else}
			<LibraryUploadButton
				libraryId={library.id}
				submitForReview={library.viewer_role !== 'owner'}
				onuploaded={refresh}
			/>
		{/if}
	</div>
	{/if}
{/snippet}

<svelte:head>
	<title>{displayName ? `${displayName} · ` : ''}{m['organize.libraries']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="card min-w-0 space-y-5 p-4 sm:p-6" aria-labelledby={library ? 'library-heading' : undefined}>
	{#if error}
		<AppMessage kind="error" inline message={error} action={{ label: m['catalog.retry'](), onclick: () => loadLibrary(page.params.id ?? '') }} />
	{:else if loading}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['catalog.loading']()}</p>
	{:else if library}
		<h1 id="library-heading" class="sr-only">{displayName}</h1>
		<BookBrowser
			scope={{ library_id: library.id }}
			showHeading={false}
			selectionEnabled
			showCoverSize
			{permissions}
			includeHidden={unlocked}
			{refreshKey}
			toolbarActions={shelfControls}
		/>
	{/if}
</section>
