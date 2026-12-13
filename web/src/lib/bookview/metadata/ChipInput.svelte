<script lang="ts">
	import { inputClass, secondaryButton } from '#lib/admin/ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import type { MetadataEditorState, TermField } from './editor-state.svelte.js';

	let { editor, field, newLabel, addLabel, removeLabel, emptyLabel, removeText }: {
		editor: MetadataEditorState;
		field: TermField;
		newLabel: string;
		addLabel: string;
		removeLabel: (name: string) => string;
		emptyLabel: string;
		removeText: string;
	} = $props();

	const inputId = $derived(`metadata-new-${field}`);
</script>

<ul class="flex min-w-0 flex-wrap gap-1.5">
	{#each editor.draft[field] as name, index (index)}
		<li class="inline-flex max-w-full items-center gap-1 rounded-full bg-slate-100 py-0.5 pl-2.5 pr-1 text-[13px]">
			<span class="break-words">{name}</span>
			<button type="button" class="inline-flex size-6 items-center justify-center rounded-full hover:bg-slate-200"
				aria-label={removeLabel(name)} title={removeText}
				onclick={() => editor.removeTerm(field, index)}><Icon name="x" class="size-3.5" /></button>
		</li>
	{/each}
</ul>
{#if !editor.draft[field].length}<p class="text-sm text-slate-500">{emptyLabel}</p>{/if}
<div class="mt-1.5 flex min-w-0 gap-2">
	<label class="sr-only" for={inputId}>{newLabel}</label>
	<input class={`${inputClass} min-w-16 flex-1`} id={inputId} placeholder={newLabel} bind:value={editor.pending[field]} oninput={() => editor.edited(field)}
		onkeydown={(event) => { if (event.key === 'Enter' || event.key === ',') { event.preventDefault(); editor.addTerm(field); } }} />
	<button type="button" class={secondaryButton} onclick={() => editor.addTerm(field)}>{addLabel}</button>
</div>
