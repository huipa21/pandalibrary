<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import RatingStars from '../RatingStars.svelte';
	import ProvenanceBadge from './ProvenanceBadge.svelte';
	import type { MetadataEditorState } from './editor-state.svelte.js';
	import { fieldLabels } from './labels.js';

	let { editor }: { editor: MetadataEditorState } = $props();

	const draft = $derived(editor.draft);
	const numberFormat = $derived(new Intl.NumberFormat(getLocale(), { maximumFractionDigits: 2 }));

	/** Provider ratings are 0-5 with decimals; the shared star component takes whole 1-10 steps. */
	function stars(score: number): number {
		return Math.min(10, Math.max(1, Math.round(score * 2)));
	}
</script>

<section class="card min-w-0 space-y-2 p-3" aria-labelledby="metadata-ratings-heading">
	<div class="flex items-center justify-between gap-2">
		<h2 id="metadata-ratings-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{fieldLabels.ratings()}</h2>
		<ProvenanceBadge {editor} field="ratings" />
	</div>
	<fieldset class="min-w-0" data-field="ratings">
		<legend class="sr-only">{fieldLabels.ratings()}</legend>
		{#if draft.ratings.length}
			<ul class="space-y-3">
				{#each draft.ratings as row (row.provider)}
					<li data-provider={row.provider} class="min-w-0 space-y-0.5">
						<span class="block truncate text-xs font-medium capitalize text-slate-600">{row.provider}</span>
						<span class="flex flex-wrap items-center gap-1.5">
							{#if row.rating == null}
								<span class="text-sm text-slate-500">–</span>
							{:else}
								<RatingStars value={stars(row.rating)} size="sm" showValue={false} />
								<span class="text-sm tabular-nums text-slate-700">{numberFormat.format(row.rating)}</span>
							{/if}
						</span>
						{#if row.count != null}
							<span class="block text-xs text-slate-500">{m['metadata.ratings.count']({ count: numberFormat.format(row.count) })}</span>
						{/if}
					</li>
				{/each}
			</ul>
		{:else}
			<p class="text-sm text-slate-500">{m['metadata.ratings.empty']()}</p>
		{/if}
	</fieldset>
</section>
