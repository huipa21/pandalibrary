<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, onMount } from 'svelte';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { catalogErrorMessage } from '#lib/catalog/errors.js';
	import { getLibrary, listBooks, personalShelfInfo } from '#lib/catalog/api.js';
	import BookBrowser from '#lib/catalog/BookBrowser.svelte';
	import BookStrip from '#lib/catalog/BookStrip.svelte';
	import type { Library, LibraryBookPermissions } from '#lib/catalog/types.js';
	import { selectedLibrary, selectLibrary } from '#lib/libraries/context.js';
	import PersonalShelfControls from '#lib/personal/PersonalShelfControls.svelte';
	import { getSessionViewer } from '#lib/shelves/api.js';
	import { isAdministrator } from '#lib/shelves/form.js';
	import LibraryUploadButton from '#lib/upload/LibraryUploadButton.svelte';

	let library = $state<Library | null>(null);
	let loading = $state(true);
	let error = $state('');
	let unlocked = $state(false);
	let refreshKey = $state(0);
	let admin = $state(false);
	let requestVersion = 0;

	onMount(() => {
		void getSessionViewer().then((viewer) => { admin = isAdministrator(viewer); }).catch(() => {});
	});

	const personal = $derived(library?.personal === true);
	const displayName = $derived(personal ? m['catalog.private_shelf.title']() : library?.name ?? '');
	const recentLabel = $derived(personal ? m['ux5.library_recent_private']() : m['ux5.library_recent_public']());
	const recentFetcher = (cursor: string | null) =>
		listBooks({ library_id: library?.id ?? 0 }, 'added', { cursor, limit: 12 });
	// A private library is managed by its owner; the public library's edit/delete
	// rights come from the viewer's administrator flag inside BookBrowser.
	const permissions = $derived<LibraryBookPermissions | undefined>(
		personal
			? { canSelect: true, canEdit: true, canDelete: true, canCopy: true, canUpload: true, canHide: true }
			: undefined
	);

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
			<LibraryUploadButton libraryId={library.id} submitForReview={false} onuploaded={refresh} />
		{:else}
			<LibraryUploadButton libraryId={library.id} submitForReview={!admin} onuploaded={refresh} />
		{/if}
	</div>
	{/if}
{/snippet}

{#snippet shelfTrailing()}
	{#if library && personal}
		<PersonalShelfControls
			{unlocked}
			onunlocked={() => { unlocked = true; refresh(); }}
			onlocked={() => { unlocked = false; refresh(); }}
			onchanged={refresh}
		/>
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
		{#if !personal || unlocked}
			{#key library.id}
				<BookStrip
					label={recentLabel}
					headingId="library-recent-heading"
					testId="library-recent"
					framed={false}
					fetcher={recentFetcher}
					detailQuery={personal ? '?include_hidden=1' : ''}
					browseHref={`/library/${library.id}`}
					{refreshKey}
				/>
			{/key}
		{/if}
		<BookBrowser
			scope={{ library_id: library.id }}
			showHeading={false}
			selectionEnabled
			showCoverSize
			showReadingStatus
			{permissions}
			includeHidden={unlocked}
			{refreshKey}
			toolbarActions={shelfControls}
			toolbarTrailingActions={shelfTrailing}
			bulkCopy={personal ? 'submit' : 'none'}
		/>
	{/if}
</section>
