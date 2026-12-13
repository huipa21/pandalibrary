<script lang="ts">
	import { onDestroy, tick, untrack } from 'svelte';
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { beforeNavigate, goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { getBookContext } from '../book-context.svelte.js';
	import MetadataEditView from '../metadata/MetadataEditView.svelte';
	import MetadataReadView from '../metadata/MetadataReadView.svelte';
	import MetadataSearchView from '../metadata/MetadataSearchView.svelte';
	import { MetadataEditorState } from '../metadata/editor-state.svelte.js';
	import Icon from '../Icon.svelte';

	type View = 'read' | 'edit' | 'search';

	const context = getBookContext();
	const book = context.book!;
	const editor = new MetadataEditorState(book, (updated) => { context.book = updated; });
	let focusField: string | null = $state(null);

	function viewParam(value: string | null): View {
		return value === 'search' || value === 'edit' ? value : 'read';
	}

	const view = $derived<View>(viewParam(page.url.searchParams.get('view')));

	$effect(() => {
		const current = context.book;
		if (current) untrack(() => editor.adopt(current));
	});

	$effect(() => {
		const ref = editor.candidate;
		const requestKey = editor.lookup?.request_key;
		untrack(() => { void editor.loadCover(ref?.cover_url ? ref : undefined, requestKey, false); });
	});

	$effect(() => {
		const ref = editor.selections.cover;
		const requestKey = editor.lookup?.request_key;
		untrack(() => { void editor.loadCover(ref, requestKey, true); });
	});

	$effect(() => {
		if (view !== 'edit' || focusField === null) return;
		const field = focusField;
		focusField = null;
		void tick().then(() => {
			const scoped = document.querySelector<HTMLElement>(`[data-field="${field}"]`);
			const target = scoped?.querySelector<HTMLElement>('input, select, textarea') ??
				document.querySelector<HTMLElement>('#metadata-title');
			target?.focus();
		});
	});

	let leaving = false;
	beforeNavigate((navigation) => {
		if (!editor.dirty || editor.saving || leaving || navigation.type === 'leave') return;
		if (navigation.to && navigation.to.url.pathname === page.url.pathname) return;
		navigation.cancel();
		void confirmAction(m['metadata.unsaved_confirm']()).then(async (accepted) => {
			if (!accepted || !navigation.to) return;
			leaving = true;
			try { await goto(navigation.to.url); }
			finally { leaving = false; }
		}).catch((error) => console.error('Could not leave the metadata editor', error));
	});

	onDestroy(() => editor.destroy());

	function viewHref(next: View): string {
		const url = new URL(page.url.href);
		if (next === 'read') url.searchParams.delete('view');
		else url.searchParams.set('view', next);
		return `${url.pathname}${url.search}${url.hash}`;
	}

	function openView(next: View) {
		void goto(viewHref(next), { replace: true, reset: false });
	}

	function beginEdit(field = 'title') {
		// Health links use the combined `isbn` field; the editor exposes the ISBN-13 input.
		focusField = field === 'isbn' ? 'isbn13' : field;
		openView('edit');
	}

	async function saveEdit() {
		if (await editor.save()) openView('read');
	}

	function cancelEdit() {
		if (editor.busy) return;
		editor.restoreAll();
		openView('read');
	}

	async function saveSearch() {
		if (await editor.save()) openView('read');
	}
</script>

<section class="metadata-tab" aria-labelledby="metadata-tab-heading">
	<h2 id="metadata-tab-heading" class="sr-only">{m['bv4.tabs.metadata']()}</h2>
	{#if !context.metadataAccessKnown}
		<p use:showLoadingAfterDelay class="text-slate-600" role="status">{m['catalog.loading']()}</p>
	{:else if context.offline}
		<AppMessage kind="info" inline message={m['metadata.tab.offline']()} />
	{:else if !context.canEditMetadata || editor.forbidden}
		<AppMessage kind="warning" inline message={m['metadata.edit.forbidden']()} />
		<a class="underline underline-offset-4 focus-visible:outline-2" href={`/books/${book.id}`}>{m['metadata.edit.back']()}</a>
	{:else if editor.error}
		<AppMessage kind="error" inline message={editor.error} />
	{:else}
		{#if editor.notice}<AppMessage kind="info" message={editor.notice} />{/if}
		{#if view === 'search'}
			<button type="button" class="inline-flex items-center gap-1.5 self-start rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm"
				disabled={editor.busy}
				onclick={() => openView('read')}><Icon name="arrow-left" />{m['bv4.tabs.metadata']()}</button>
			<MetadataSearchView {editor} coverSource={editor.uploadedCoverUrl ?? context.coverSource} onSave={saveSearch} />
		{:else if view === 'edit'}
			<MetadataEditView {editor} coverSource={editor.uploadedCoverUrl ?? context.coverSource}
				onSearch={() => openView('search')} onCancel={cancelEdit} onSave={saveEdit} />
		{:else}
			<MetadataReadView {editor} coverSource={editor.uploadedCoverUrl ?? context.coverSource}
				onEdit={beginEdit} onSearch={() => openView('search')} />
		{/if}
	{/if}
</section>

<style>
	.metadata-tab { display: grid; gap: 1rem; min-width: 0; }
</style>
