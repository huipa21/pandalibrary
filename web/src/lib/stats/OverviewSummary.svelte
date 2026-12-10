<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { api } from '#lib/api/client.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { translate } from '#lib/paging/translate.js';
	import { formatDuration, localDateString, statsErrorKey } from './api.js';
	import { fetchBookStats, formatCount } from './book-api.js';
	import type { BookStatsResponse } from './book-types.js';
	import { currentPeriod } from './periods.js';
	import { deltaPercent, formatDeltaPercent, previousPeriodLabel } from './recent-activity.js';
	import type { RecentResponse } from './recent-activity-types.js';
	import StatsCard from './StatsCard.svelte';

	type ReadingState =
		| { status: 'loading' }
		| { status: 'ready'; data: RecentResponse }
		| { status: 'error'; error: unknown };
	type BooksState =
		| { status: 'loading' }
		| { status: 'ready'; data: BookStatsResponse }
		| { status: 'error'; error: unknown };

	const controller = new AbortController();
	const locale = $derived(getLocale());
	const timeZone = $derived(displayPreferences.timeZone);
	const year = $derived(localDateString(new Date(), timeZone).slice(0, 4));
	let reading = $state<ReadingState>({ status: 'loading' });
	let books = $state<BooksState>({ status: 'loading' });
	const delta = $derived(reading.status === 'ready'
		? deltaPercent(reading.data.summary.active_seconds, reading.data.summary.previous.active_seconds)
		: null);
	const addedThisYear = $derived(books.status === 'ready'
		? books.data.added_over_time
			.filter((bucket) => bucket.key.startsWith(`${year}-`))
			.reduce((sum, bucket) => sum + bucket.count, 0)
		: 0);
	const topAuthor = $derived(books.status === 'ready' ? books.data.top_authors[0]?.name ?? '—' : '—');

	onMount(() => {
		void loadReading();
		void loadBooks();
	});
	onDestroy(() => controller.abort());

	async function loadReading() {
		try {
			const period = currentPeriod('month', new Date(), timeZone);
			const query = new URLSearchParams({
				unit: period.unit, anchor: period.anchor, timezone: timeZone
			});
			const data = await api.request<RecentResponse>(`/stats/reading/recent?${query}`, {
				signal: controller.signal, cache: 'no-store'
			});
			if (controller.signal.aborted) return;
			reading = { status: 'ready', data };
		} catch (error) {
			if (controller.signal.aborted) return;
			console.error('Could not load the monthly reading summary', error);
			reading = { status: 'error', error };
		}
	}

	async function loadBooks() {
		try {
			const data = await fetchBookStats(timeZone, controller.signal);
			if (controller.signal.aborted) return;
			books = { status: 'ready', data };
		} catch (error) {
			if (controller.signal.aborted) return;
			console.error('Could not load the library summary', error);
			books = { status: 'error', error };
		}
	}
</script>

<div class="grid min-w-0 gap-6 lg:grid-cols-2" data-overview-summary>
	<StatsCard title={m['stats.overview.reading.title']()} description={m['stats.overview.reading.description']()}>
		{#if reading.status === 'loading'}
			<p use:showLoadingAfterDelay class="text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
		{:else if reading.status === 'error'}
			<AppMessage kind="error">
				<div class="min-w-0 flex-1 space-y-2">
					<p>{translate(statsErrorKey(reading.error))}</p>
					{#if requestErrorKind(reading.error) === 'unauthorized'}
						<a class="underline" href="/login">{m['stats.sign_in']()}</a>
					{:else}
						<button type="button" class="underline" onclick={() => { reading = { status: 'loading' }; void loadReading(); }}>{m['stats.retry']()}</button>
					{/if}
				</div>
			</AppMessage>
		{:else}
			{@const data = reading.data}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3">
				<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(data.summary.active_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.total_time']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.summary.books, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.books']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.summary.session_count, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.sessions']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.summary.active_days, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.active_days']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(data.summary.avg_active_day_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.average_day']()}</dt></div>
			</dl>
			<p class="text-sm text-slate-600">
				{#if delta === null}
					{m['stats.recent.no_previous']()}
				{:else}
					<strong class="font-semibold text-slate-900">{formatDeltaPercent(delta)}</strong>
					{previousPeriodLabel(data.unit)}
				{/if}
			</p>
			<a class="text-sm font-medium text-slate-700 underline underline-offset-2 hover:text-slate-900 focus-visible:outline-2" href="/stats/reading">{m['stats.overview.reading.link']()}</a>
		{/if}
	</StatsCard>

	<StatsCard title={m['stats.overview.books.title']()} description={m['stats.overview.books.description']()}>
		{#if books.status === 'loading'}
			<p use:showLoadingAfterDelay class="text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
		{:else if books.status === 'error'}
			<AppMessage kind="error">
				<div class="min-w-0 flex-1 space-y-2">
					<p>{translate(statsErrorKey(books.error))}</p>
					{#if requestErrorKind(books.error) === 'unauthorized'}
						<a class="underline" href="/login">{m['stats.sign_in']()}</a>
					{:else}
						<button type="button" class="underline" onclick={() => { books = { status: 'loading' }; void loadBooks(); }}>{m['stats.retry']()}</button>
					{/if}
				</div>
			</AppMessage>
		{:else}
			{@const data = books.data}
			<dl class="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3">
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.total_books, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.overview.books.total']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.languages.length, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.overview.books.languages']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(data.formats.length, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.overview.books.formats']()}</dt></div>
				<div class="min-w-0"><dd class="truncate text-lg font-semibold text-slate-900" title={topAuthor}>{topAuthor}</dd><dt class="text-xs text-slate-500">{m['stats.overview.books.top_author']()}</dt></div>
				<div><dd class="text-lg font-semibold text-slate-900">{formatCount(addedThisYear, locale)}</dd><dt class="text-xs text-slate-500">{m['stats.overview.books.added_this_year']()}</dt></div>
			</dl>
			<a class="text-sm font-medium text-slate-700 underline underline-offset-2 hover:text-slate-900 focus-visible:outline-2" href="/stats/books">{m['stats.overview.books.link']()}</a>
		{/if}
	</StatsCard>
</div>
