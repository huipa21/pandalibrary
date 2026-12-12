<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { onDestroy, onMount } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { api } from '#lib/api/client.js';
	import { translate } from '#lib/paging/translate.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { formatCalendar, statsErrorKey } from './api.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { displayPreferences } from '#lib/display/preferences.svelte.js';
	import { currentPeriod, formatPeriodRange, type Period, type PeriodUnit } from './periods.js';
	import type { RecentResponse } from './recent-activity-types.js';
	import RecentStatsBar, { type RecentSelection } from './RecentStatsBar.svelte';
	import RecentCoverGallery from './RecentCoverGallery.svelte';
	import RecentTimeline from './RecentTimeline.svelte';
	import RecentPeriodSelect from './RecentPeriodSelect.svelte';

	type LoadState =
		| { status: 'loading' }
		| { status: 'ready'; data: RecentResponse }
		| { status: 'error'; error: unknown };

	let unit = $state<PeriodUnit>('month');
	/** Empty until the first period is resolved, so the first request and the selects share one anchor. */
	let anchor = $state<string>('');
	let result = $state<LoadState>({ status: 'loading' });
	/** True while a new period loads over already-rendered data, so the body dims instead of collapsing. */
	let pending = $state(false);
	let selectedBookID = $state<number | null>(null);
	let controller: AbortController | null = null;
	let generation = 0;
	let destroyed = false;
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';
	const dateLocale = $derived(getLocale());
	const timeZone = $derived(displayPreferences.timeZone);

	onMount(() => void start());
	onDestroy(() => {
		destroyed = true;
		generation++;
		controller?.abort();
	});

	/** Resolves the stored viewer zone before anchoring, so a cold cache cannot pick the wrong period. */
	async function start() {
		const period = currentPeriod('month', new Date(), timeZone);
		unit = period.unit;
		anchor = period.anchor;
		void load(period);
	}

	async function load(period: Period) {
		controller?.abort();
		const current = new AbortController();
		controller = current;
		const version = ++generation;
		pending = true;
		// Keep the previous period on screen while the next one loads; only a cold load shows the loading text.
		if (result.status !== 'ready') result = { status: 'loading' };
		try {
			const query = new URLSearchParams({
				unit: period.unit, anchor: period.anchor, timezone: timeZone
			});
			const data = await api.request<RecentResponse>(`/stats/reading/recent?${query}`, {
				signal: current.signal, cache: 'no-store'
			});
			if (current.signal.aborted || destroyed || version !== generation) return;
			if (data.unit !== period.unit || data.anchor !== period.anchor || data.timezone !== timeZone) {
				throw new Error('Recent reading returned a different period or timezone.');
			}
			result = { status: 'ready', data };
			selectedBookID = null;
		} catch (error) {
			if (current.signal.aborted || destroyed || version !== generation) return;
			console.error('Could not load recent reading', error);
			result = { status: 'error', error };
		} finally {
			if (version === generation) pending = false;
			if (controller === current) controller = null;
		}
	}

	function changePeriod(period: Period) {
		if (period.unit === unit && period.anchor === anchor) return;
		unit = period.unit;
		anchor = period.anchor;
		void load(period);
	}

	function retry() {
		void load({ unit, anchor });
	}

	function formatDate(value: string): string {
		return formatCalendar(value, dateLocale);
	}

	function selection(data: RecentResponse): RecentSelection {
		if (selectedBookID === null) {
			return {
				...data.summary,
				previous_active_seconds: data.summary.previous.active_seconds
			};
		}
		const book = data.books.find((item) => item.book_id === selectedBookID);
		if (!book) {
			return {
				active_seconds: 0, books: 1, session_count: 0, active_days: 0,
				avg_active_day_seconds: 0,
				previous_active_seconds: null
			};
		}
		return {
			active_seconds: book.active_seconds,
			books: 1,
			session_count: book.session_count,
			active_days: book.active_days,
			avg_active_day_seconds: book.active_days > 0
				? Math.floor(book.active_seconds / book.active_days) : 0,
			previous_active_seconds: book.previous_active_seconds
		};
	}
</script>

<section id="recent" class="card min-w-0" aria-labelledby="recent-heading" aria-busy={result.status === 'loading' || pending}>
	<header class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4">
		<div class="flex min-w-0 flex-wrap items-baseline gap-x-3 gap-y-1">
			<h2 id="recent-heading" class="text-base font-semibold text-slate-900">{m['stats.recent.title']()}</h2>
			{#if anchor}<p class="text-xs text-slate-500">{formatPeriodRange(unit, anchor, dateLocale)}</p>{/if}
		</div>
		<RecentPeriodSelect {unit} {anchor} onchange={changePeriod} />
	</header>

	{#if result.status === 'loading'}
		<p use:showLoadingAfterDelay class="p-5 text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
	{:else if result.status === 'error'}
		<AppMessage kind="error" class="m-5">
			<div class="min-w-0 flex-1 space-y-2">
				<p>{translate(statsErrorKey(result.error))}</p>
				{#if requestErrorKind(result.error) === 'unauthorized'}
					<a class="underline {focusRing}" href="/login">{m['stats.sign_in']()}</a>
				{:else}
					<button type="button" class="underline {focusRing}" onclick={retry}>{m['stats.retry']()}</button>
				{/if}
			</div>
		</AppMessage>
	{:else}
		{@const data = result.data}
		<div class="space-y-5 p-4 transition-opacity duration-150 sm:p-5" class:opacity-60={pending}>
			<RecentStatsBar selection={selection(data)} />
			<RecentCoverGallery books={data.books} {selectedBookID} onselect={(id) => (selectedBookID = id)} />
			<RecentTimeline daily={data.daily} unit={data.unit} {selectedBookID} />
		</div>
	{/if}
</section>
