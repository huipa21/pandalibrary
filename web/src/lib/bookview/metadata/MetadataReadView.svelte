<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { createDraft } from '#lib/metadata/editor.js';
	import type { MergeField } from '#lib/metadata/types.js';
	import { draftValues, fieldLabels, sourceLabel } from './labels.js';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import MetadataCoverRail from './MetadataCoverRail.svelte';
	import MetadataHealth from './MetadataHealth.svelte';
	import MetadataSection from './MetadataSection.svelte';
	import ProviderRatings from './ProviderRatings.svelte';

	let { editor, coverSource, onEdit, onSearch }: {
		editor: MetadataEditorState;
		coverSource: string | null;
		onEdit: (field?: string) => void;
		onSearch: () => void;
	} = $props();

	const saved = $derived(createDraft(editor.book));
	const hasCover = $derived(Boolean(editor.selections.cover || coverSource));
	const sources = $derived(editor.book.field_sources ?? []);

	function text(field: MergeField): string {
		const values = draftValues(saved, field);
		return values.length ? values.join(', ') : '—';
	}
</script>

{#snippet row(field: string, label: string, value: string)}
	<div class={`grid grid-cols-[7.5rem_minmax(0,1fr)] items-baseline gap-2 text-sm`} data-field={field}>
		<dt class="text-slate-500">{label}</dt>
		<dd class="min-w-0 text-slate-800 [overflow-wrap:anywhere]">{value}</dd>
	</div>
{/snippet}

<form aria-label={m['metadata.form.name']()} class="min-w-0">
	<div class="grid min-w-0 gap-4 md:grid-cols-[minmax(10rem,14rem)_minmax(0,1fr)]">
		<div class="grid min-w-0 content-start gap-4">
			<MetadataCoverRail mode="read" {editor} {coverSource} onEdit={() => onEdit()} {onSearch} />
			<ProviderRatings {editor} />
			<MetadataHealth draft={saved} {hasCover} onJump={(field) => onEdit(field)} />
		</div>

		<div class="grid min-w-0 content-start gap-4">
			<MetadataSection id="metadata-section-book" title={m['metadata.section.book']()}>
				<dl class="grid gap-x-4 gap-y-1.5">
					{@render row('original_title', fieldLabels.original_title(), text('original_title'))}
				</dl>
			</MetadataSection>

			<MetadataSection id="metadata-section-sources" title={m['metadata.section.sources']()}>
				{#if sources.length}
					<dl class="grid gap-x-4 gap-y-1.5 text-sm">
						{#each sources as source (`${source.field}:${source.source}`)}
							<div class="grid grid-cols-[7.5rem_minmax(0,1fr)] items-baseline gap-2">
								<dt class="text-slate-500">{source.field}</dt>
								<dd class="min-w-0 text-slate-800 [overflow-wrap:anywhere]">
									{sourceLabel(source.source)}{#if source.source_ref}<span class="text-slate-500"> · {source.source_ref}</span>{/if}
								</dd>
							</div>
						{/each}
					</dl>
				{:else}
					<p class="text-sm text-slate-800">—</p>
				{/if}
			</MetadataSection>
		</div>
	</div>
</form>
