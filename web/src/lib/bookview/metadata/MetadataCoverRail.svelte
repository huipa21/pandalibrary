<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { secondaryButton } from '#lib/admin/ui.js';
	import { iconControlClass, primaryIconControlClass } from '#lib/catalog/filter-styles.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import Icon from '../Icon.svelte';
	import ProvenanceBadge from './ProvenanceBadge.svelte';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import { fieldLabels } from './labels.js';

	let { editor, coverSource, mode, onEdit, onSearch, onCancel, onSave }: {
		editor: MetadataEditorState;
		coverSource: string | null;
		mode: 'read' | 'edit';
		onEdit?: () => void;
		onSearch: () => void;
		onCancel?: () => void;
		onSave?: () => void;
	} = $props();

	const blocked = $derived(editor.busy || editor.lookupPending);

	function uploadCover(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		input.value = '';
		if (file) void editor.uploadCover(file);
	}
</script>

<div class="grid min-w-0 content-start gap-3">
	<section class="card min-w-0 space-y-2.5 p-3" aria-labelledby="metadata-cover-heading">
		<div class="flex items-center justify-between gap-2">
			<h2 id="metadata-cover-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{fieldLabels.cover()}</h2>
			<ProvenanceBadge {editor} field="cover" />
		</div>

		<fieldset class="min-w-0" data-field="cover" disabled={mode === 'edit' && blocked}>
			<legend class="sr-only">{fieldLabels.cover()}</legend>
			{#if editor.selections.cover}
				<p class="mb-2 text-sm text-slate-700">{m['metadata.cover.chosen']({ provider: editor.selections.cover.provider })}</p>
				{#if editor.chosenCoverPending}
					<p class="text-sm text-slate-600" role="status">{m['metadata.cover.previewing']()}</p>
				{:else if editor.chosenCoverUrl}
					<img class="block max-h-64 w-full rounded-md bg-slate-50 object-contain"
						src={editor.chosenCoverUrl} alt={m['metadata.cover.preview_alt']({ provider: editor.selections.cover.provider })} />
				{:else if editor.chosenCoverError}
					<AppMessage kind="error" inline message={editor.chosenCoverError} />
				{/if}
			{:else if coverSource}
				<img class="block max-h-64 w-full rounded-md bg-slate-50 object-contain" src={coverSource} alt={m['metadata.cover.current_alt']()} />
			{:else}
				<p class="grid aspect-[2/3] w-24 place-items-center rounded-md bg-slate-50 px-2 text-center text-xs text-slate-500">{m['metadata.cover.none']()}</p>
			{/if}
		</fieldset>

		<div class="cover-actions flex flex-wrap gap-1.5" aria-busy={editor.uploading}>
			{#if mode === 'read'}
				<button type="button" class={iconControlClass} aria-label={m['metadata.view.edit']()} title={m['metadata.view.edit']()}
					onclick={() => onEdit?.()}><Icon name="pencil" /></button>
				<button type="button" class={iconControlClass} aria-label={m['metadata.search.open']()} title={m['metadata.search.open']()}
					disabled={blocked} onclick={onSearch}><Icon name="search" /></button>
			{:else}
				<button type="button" class={iconControlClass} aria-label={m['metadata.cover.upload']()} title={m['metadata.cover.upload']()}
					disabled={blocked} onclick={() => document.getElementById('metadata-cover-upload')?.click()}><Icon name="upload" /></button>
				<button type="button" class={iconControlClass} aria-label={m['metadata.restore_all']()} title={m['metadata.restore_all']()}
					disabled={blocked || !editor.dirty} onclick={() => editor.restoreAll()}><Icon name="undo" /></button>
				<button type="button" class={iconControlClass} aria-label={m['metadata.search.open']()} title={m['metadata.search.open']()}
					disabled={blocked} onclick={onSearch}><Icon name="search" /></button>
				<button type="button" class={iconControlClass} aria-label={m['metadata.edit.cancel']()} title={m['metadata.edit.cancel']()}
					disabled={editor.busy} onclick={() => onCancel?.()}><Icon name="x" /></button>
				<button type="submit" class={primaryIconControlClass} aria-label={m['metadata.edit.save']()} title={m['metadata.edit.save']()}
					disabled={blocked || !editor.dirty}
					onclick={(event) => { event.preventDefault(); onSave?.(); }}><Icon name="save" /></button>
			{/if}
		</div>

		{#if mode === 'edit'}
			<input id="metadata-cover-upload" class="sr-only" type="file" accept="image/jpeg,image/png,image/webp"
				aria-label={m['metadata.cover.upload']()} disabled={blocked} onchange={uploadCover} />
		{/if}

		{#if editor.uploadError}<AppMessage kind="error" inline message={editor.uploadError} />{/if}
		{#if editor.saveError}<AppMessage kind="error" inline message={editor.saveError} />{/if}
		{#if editor.recoveryBlocked}
			<button type="button" class={`${secondaryButton} w-full`} disabled={editor.saving || editor.recovering}
				onclick={() => editor.recoverFromConflict()}>{m['metadata.save.retry_recovery']()}</button>
		{/if}
	</section>
</div>
