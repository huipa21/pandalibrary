<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import type { MetadataDraft } from '#lib/metadata/editor.js';
	import { metadataHealth, type HealthField } from '#lib/metadata/health.js';
	import ProgressBar from '#lib/ui/ProgressBar.svelte';
	import { fieldLabels } from './labels.js';

	let { draft, hasCover, onJump }: {
		draft: MetadataDraft;
		hasCover: boolean;
		onJump?: (field: HealthField) => void;
	} = $props();

	const health = $derived(metadataHealth(draft, hasCover));

	const labels = $derived<Record<HealthField, string>>({
		title: fieldLabels.title(),
		authors: fieldLabels.authors(),
		description: fieldLabels.description(),
		cover: fieldLabels.cover(),
		language: fieldLabels.language(),
		publisher: fieldLabels.publisher(),
		published_date: fieldLabels.published_date(),
		page_count: fieldLabels.page_count(),
		series: fieldLabels.series(),
		genres: fieldLabels.genres(),
		tags: fieldLabels.tags(),
		isbn: m['metadata.health.isbn']()
	});

	const score = $derived(m['metadata.health.score']({ filled: health.filled, total: health.total }));

	function jump(field: HealthField) {
		const target = document.querySelector<HTMLElement>(
			`[data-field="${field === 'isbn' ? 'isbn13' : field}"]`
		);
		if (!target) return;
		target.scrollIntoView({ behavior: 'smooth', block: 'center' });
		target.querySelector<HTMLElement>('input, select, textarea')?.focus({ preventScroll: true });
	}
</script>

<section class="card min-w-0 space-y-3 p-4" aria-labelledby="metadata-health-heading">
	<h2 id="metadata-health-heading" class="text-xs font-semibold tracking-wider text-slate-500 uppercase">{m['metadata.health.title']()}</h2>
	<div class="flex items-center gap-2">
		<span class="shrink-0 text-sm font-semibold tabular-nums text-slate-700">{health.filled} / {health.total}</span>
		<ProgressBar class="min-w-0 flex-1" value={health.filled} max={health.total} label={score} />
	</div>
	{#if health.missing.length}
		<div class="space-y-1.5">
			<p class="text-xs font-medium text-slate-500">{m['metadata.health.missing']()}</p>
			<ul class="flex flex-wrap gap-1.5">
				{#each health.missing as field (field)}
					<li>
						<button type="button"
							class="app-focus-ring rounded-full border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs text-slate-700 hover:bg-slate-100"
							aria-label={m['metadata.health.jump']({ field: labels[field] })}
							onclick={() => onJump ? onJump(field) : jump(field)}>{labels[field]}</button>
					</li>
				{/each}
			</ul>
		</div>
	{:else}
		<p class="text-sm text-emerald-800">{m['metadata.health.complete']()}</p>
	{/if}
</section>
