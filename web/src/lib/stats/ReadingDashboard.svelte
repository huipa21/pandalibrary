<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { api, ApiError } from '#lib/api/client.js';
	import { translate } from '#lib/paging/translate.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { statsErrorKey } from './api.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import type { HeatmapStats } from './reading-types.js';
	import YearSelect from './YearSelect.svelte';
	import ReadingHeatmap from './ReadingHeatmap.svelte';
	import ReadingSection from './ReadingSection.svelte';
	import DashboardTabs from '#lib/dashboard/DashboardTabs.svelte';

	type LoadState =
		| { status: 'loading' }
		| { status: 'ready'; data: HeatmapStats }
		| { status: 'error'; error: unknown };
	const timeZone = $derived(displayPreferences.timeZone);
	const currentYear = new Date().getFullYear();
	let year = $state<number>(currentYear);
	let results = $state<Record<number, LoadState>>({});
	const controller = new AbortController();
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';

	onMount(() => void load(currentYear));
	onDestroy(() => controller.abort());

	async function load(year: number) {
		if (results[year]?.status === 'loading' || results[year]?.status === 'ready') return;
		results[year] = { status: 'loading' };
		try {
			const data = await api.request<HeatmapStats>(
				`/stats/reading/heatmap?${new URLSearchParams({ year: String(year).padStart(4, '0'), timezone: timeZone })}`,
				{ signal: controller.signal, cache: 'no-store' }
			);
			if (controller.signal.aborted) return;
			if (data.year !== year || data.timezone !== timeZone) throw new Error('Reading statistics returned a different year or timezone.');
			results[year] = { status: 'ready', data };
		} catch (error) {
			if (controller.signal.aborted) return;
			console.error('Could not load yearly reading stats', error);
			results[year] = { status: 'error', error };
		}
	}

	function selectYear(next: number) {
		year = next;
		void load(next);
	}
</script>

<svelte:head>
	<title>{m['organize.reading']()} · {m['common.app_name']()}</title>
</svelte:head>

{#snippet panel(title: string)}
	{@const result = results[year]}
	<section class="card min-w-0" aria-label={title} aria-busy={!result || result.status === 'loading'}>
		<header class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-3">
			<h2 class="text-base font-semibold text-slate-900">{title}</h2>
			<div class="flex items-center gap-2">
				<YearSelect {year} onchange={(value) => { if (value !== 'all') selectYear(value); }} />
			</div>
		</header>
		<div class="min-w-0 p-4 sm:p-5">
			{#if !result || result.status === 'loading'}
				<p use:showLoadingAfterDelay class="text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
			{:else if result.status === 'error'}
				{@const kind = requestErrorKind(result.error)}
				<AppMessage kind="error">
					<div class="min-w-0 flex-1 space-y-2">
						<p>{translate(statsErrorKey(result.error))}</p>
						{#if result.error instanceof ApiError && typeof result.error.problem?.detail === 'string'}
							<p>{m['stats.error.detail']({ detail: result.error.problem.detail })}</p>
						{/if}
						{#if kind === 'unauthorized'}
							<a class="underline {focusRing}" href="/login">{m['stats.sign_in']()}</a>
						{:else}
							<button class="underline {focusRing}" onclick={() => load(year)}>{m['stats.retry']()}</button>
						{/if}
					</div>
				</AppMessage>
			{:else}
				<ReadingHeatmap data={result.data} />
			{/if}
		</div>
	</section>
{/snippet}

<section class="space-y-3" aria-labelledby="reading-stats-heading">
	<h1 id="reading-stats-heading" class="sr-only">{m['organize.reading']()}</h1>
	<DashboardTabs />
	{@render panel(m['stats.reading.heatmap']())}
	<ReadingSection />
</section>
