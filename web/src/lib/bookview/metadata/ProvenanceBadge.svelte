<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import type { MergeField } from '#lib/metadata/types.js';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import { fieldSource, sourceLabel } from './labels.js';

	let { editor, field }: { editor: MetadataEditorState; field: MergeField } = $props();

	const selected = $derived(editor.selections[field]);
	const saved = $derived(fieldSource(editor.book, field));
	const base = 'inline-flex max-w-40 items-center overflow-hidden text-ellipsis whitespace-nowrap rounded-full border px-1.5 text-[11px] leading-5';
</script>

{#if selected}
	<span class={`${base} border-emerald-300 bg-emerald-50 text-emerald-800`} data-provenance="pending" title={m['metadata.source.pending']({ provider: selected.provider })}>
		→ {selected.provider}
	</span>
{:else if saved}
	<span class={`${base} border-slate-200 bg-slate-50 text-slate-600`} data-provenance={saved.source} title={m['metadata.source.label']({ source: sourceLabel(saved.source) })}>
		{sourceLabel(saved.source)}
	</span>
{/if}
