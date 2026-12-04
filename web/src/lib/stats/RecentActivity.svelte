<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { onDestroy, onMount, tick } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { api } from '#lib/api/client.js';
	import BookCover from '#lib/bookview/BookCover.svelte';
	import { translate } from '#lib/paging/translate.js';
	import { requestErrorKind } from '#lib/paging/errors.js';
	import { formatCalendar, formatDuration, localDateString, statsErrorKey } from './api.js';
	import { displayPreferences, loadDisplaySettings } from '#lib/display/preferences.svelte.js';
	import { currentPeriod, formatPeriodRange, type Period, type PeriodUnit } from './periods.js';
	import {
		deltaPercent, formatDeltaPercent, formatPercent, formatProgress, formatProgressGain,
		groupCurrentBooks, relativeLastRead, sharePercent, sortRecentBooks,
		type ActivityBucket, type RecentSort, type RelativeRead
	} from './recent-activity.js';
	import type { RecentBook, RecentResponse } from './recent-activity-types.js';
	import RecentTimeline from './RecentTimeline.svelte';
	import RecentPeriodSelect from './RecentPeriodSelect.svelte';
	import RecentMilestones from './RecentMilestones.svelte';
	import RecentBookComparison from './RecentBookComparison.svelte';

	type LoadState =
		| { status: 'loading' }
		| { status: 'ready'; data: RecentResponse }
		| { status: 'error'; error: unknown };

	let unit = $state<PeriodUnit>('month');
	/** Empty until display settings resolve, so the first request and the selects share one anchor. */
	let anchor = $state<string>('');
	let sort = $state<RecentSort>('recent');
	let result = $state<LoadState>({ status: 'loading' });
	let controller: AbortController | null = null;
	let generation = 0;
	let destroyed = false;
	let comparisonBook = $state<RecentBook | null>(null);
	let comparisonTrigger: HTMLButtonElement | null = null;
	const focusRing = 'focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900';
	const locale = $derived(getLocale());
	const dateLocale = $derived(getLocale());
	const timeZone = $derived(displayPreferences.timeZone);
	/** Real today in the viewer zone, so historical periods never render "Today" for old sessions. */
	const today = $derived(localDateString(new Date(), timeZone));
	const books = $derived(result.status === 'ready' ? sortRecentBooks(result.data.books, sort) : []);
	const maximumSeconds = $derived(Math.max(0, ...books.map((book) => book.active_seconds)));
	const delta = $derived(result.status === 'ready'
		? deltaPercent(result.data.summary.active_seconds, result.data.summary.previous.active_seconds)
		: null);
	const currentGroups = $derived(result.status === 'ready'
		? groupCurrentBooks(result.data.current, today)
		: { slowing: [], inactive: [] });
	const bucketKeys = ['slowing', 'inactive'] as const;

	onMount(() => void start());
	onDestroy(() => {
		destroyed = true;
		generation++;
		controller?.abort();
	});
	$effect(() => {
		if (!comparisonBook) return;
		const onPop = () => finishClose();
		window.addEventListener('popstate', onPop);
		return () => window.removeEventListener('popstate', onPop);
	});

	/** Resolves the stored viewer zone before anchoring, so a cold cache cannot pick the wrong period. */
	async function start() {
		await loadDisplaySettings();
		const period = currentPeriod('month', new Date(), timeZone);
		unit = period.unit;
		anchor = period.anchor;
		void load(period);
	}

	async function load(period: Period) {
		await loadDisplaySettings();
		controller?.abort();
		const current = new AbortController();
		controller = current;
		const version = ++generation;
		result = { status: 'loading' };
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
		} catch (error) {
			if (current.signal.aborted || destroyed || version !== generation) return;
			console.error('Could not load recent reading', error);
			result = { status: 'error', error };
		} finally {
			if (controller === current) controller = null;
		}
	}

	function changePeriod(period: Period) {
		if (period.unit === unit && period.anchor === anchor) return;
		unit = period.unit;
		anchor = period.anchor;
		void load(period);
	}

	/** Comparison phrasing follows the selected calendar unit. */
	function previousLabel(value: string): string {
		switch (value) {
			case 'week': return m['stats.recent.previous.week']();
			case 'year': return m['stats.recent.previous.year']();
			default: return m['stats.recent.previous.month']();
		}
	}

	function lastReadLabel(value: RelativeRead): string {
		switch (value.kind) {
			case 'today': return m['stats.recent.today']();
			case 'yesterday': return m['stats.recent.yesterday']();
			case 'days': return m['stats.recent.days_ago']({ days: value.days });
			default: return value.date;
		}
	}

	function authors(book: RecentBook): string {
		return book.authors.join(', ') || m['stats.recent.unknown_author']();
	}

	function retry() {
		void load({ unit, anchor });
	}

	function formatDate(value: string): string {
		return formatCalendar(value, dateLocale);
	}

	function openComparison(book: RecentBook, trigger: HTMLButtonElement) {
		if (comparisonBook) return;
		comparisonTrigger = trigger;
		comparisonBook = book;
		history.pushState({ ...history.state, recentBookComparison: book.book_id }, '');
	}

	function finishClose() {
		const trigger = comparisonTrigger;
		comparisonBook = null;
		comparisonTrigger = null;
		void tick().then(() => trigger?.focus());
	}

	function closeComparison() {
		if (history.state?.recentBookComparison) history.back();
		else finishClose();
	}

	function bucketLabel(bucket: ActivityBucket): string {
		return bucket === 'slowing'
			? m['stats.recent.current.slowing']()
			: m['stats.recent.current.inactive']();
	}

	function localeNumber(value: number): string {
		return new Intl.NumberFormat(locale).format(value);
	}
</script>

<section id="recent" class="card min-w-0" aria-labelledby="recent-heading" aria-busy={result.status === 'loading'}>
	<header class="flex flex-wrap items-start justify-between gap-3 border-b border-slate-200 px-5 py-4">
		<div>
			<h2 id="recent-heading" class="text-base font-semibold text-slate-900">{m['stats.recent.title']()}</h2>
			<p class="mt-1 text-xs text-slate-500">{timeZone}</p>
		</div>
		<RecentPeriodSelect {unit} {anchor} onchange={changePeriod} />
	</header>

	{#if result.status === 'loading'}
		<p use:showLoadingAfterDelay class="p-5 text-sm text-slate-600" role="status">{m['stats.loading']()}</p>
	{:else if result.status === 'error'}
		<div class="space-y-2 p-5 text-sm text-red-800" role="alert">
			<p>{translate(statsErrorKey(result.error))}</p>
			{#if requestErrorKind(result.error) === 'unauthorized'}
				<a class="underline {focusRing}" href="/login">{m['stats.sign_in']()}</a>
			{:else}
				<button type="button" class="underline {focusRing}" onclick={retry}>{m['stats.retry']()}</button>
			{/if}
		</div>
	{:else}
		{@const data = result.data}
		<div class="space-y-5 p-4 sm:p-5">
			<div class="flex flex-wrap items-end justify-between gap-3">
				<dl class="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3 lg:grid-cols-5" aria-label={m['stats.recent.summary']()}>
					<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(data.summary.active_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.total_time']()}</dt></div>
					<div><dd class="text-lg font-semibold text-slate-900">{localeNumber(data.summary.books)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.books']()}</dt></div>
					<div><dd class="text-lg font-semibold text-slate-900">{localeNumber(data.summary.session_count)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.sessions']()}</dt></div>
					<div><dd class="text-lg font-semibold text-slate-900">{localeNumber(data.summary.active_days)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.active_days']()}</dt></div>
					<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(data.summary.avg_active_day_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.average_day']()}</dt></div>
				</dl>
				<p class="text-sm text-slate-600" data-testid="recent-comparison">
					{#if delta === null}
						{m['stats.recent.no_previous']()}
					{:else}
						<strong class="font-semibold text-slate-900">{formatDeltaPercent(delta)}</strong>
						{previousLabel(data.unit)}
					{/if}
				</p>
			</div>

			<RecentTimeline daily={data.daily} books={data.books} weekly={data.unit === 'year'} />

			<section class="border-t border-slate-200 pt-4" aria-labelledby="recent-current-heading">
				<div class="flex flex-wrap items-center justify-between gap-3">
					<div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
						<h3 id="recent-current-heading" class="text-sm font-semibold text-slate-800">{m['stats.recent.current.title']()}</h3>
						<p class="text-xs text-slate-500">{formatPeriodRange(unit, anchor, locale)}</p>
					</div>
					<label class="sr-only" for="recent-sort">{m['stats.recent.sort']()}</label>
					<select id="recent-sort" class="rounded-md border border-slate-300 bg-white px-2 py-1.5 text-sm text-slate-700 {focusRing}" bind:value={sort}>
						<option value="recent">{m['stats.recent.sort.recent']()}</option>
						<option value="time">{m['stats.recent.sort.time']()}</option>
						<option value="progress">{m['stats.recent.sort.progress']()}</option>
					</select>
				</div>
				{#if data.current.length === 0}
					<p class="mt-2 text-sm text-slate-500">{m['stats.recent.current.empty']()}</p>
				{:else}
					<div class="mt-3 grid gap-4 md:grid-cols-2">
						{#each bucketKeys as bucket (bucket)}
							{@const items = currentGroups[bucket]}
							{#if items.length > 0}
								<section class="min-w-0" aria-labelledby={`recent-current-${bucket}`}>
									<h4 id={`recent-current-${bucket}`} class="text-xs font-medium uppercase tracking-wide text-slate-500">{bucketLabel(bucket)}</h4>
									<ul class="mt-2 space-y-2">
										{#each items as book (book.book_id)}
											<li class="flex min-w-0 items-center gap-2">
												<a href={`/books/${book.book_id}`} tabindex="-1" aria-hidden="true" class="recent-cover block w-7 shrink-0">
													<BookCover id={book.book_id} title={book.title} coverUrl={book.cover_url} size="xs" />
												</a>
												<div class="min-w-0">
													<a class="block truncate text-sm text-slate-800 underline-offset-2 hover:underline {focusRing}" href={`/books/${book.book_id}`}>{book.title}</a>
													<p class="text-xs text-slate-500">
														{#if book.last_read === null}
															{m['stats.recent.current.never']()}
														{:else}
															<time datetime={book.last_read}>{lastReadLabel(relativeLastRead(book.last_read, today))}</time>
														{/if}
													</p>
												</div>
											</li>
										{/each}
									</ul>
								</section>
							{/if}
						{/each}
					</div>
				{/if}
			</section>

			{#if books.length === 0}
				<p class="rounded-md border border-dashed border-slate-300 bg-white p-6 text-center text-sm text-slate-600" role="status">{m['stats.recent.empty']()}</p>
			{:else}
				<table class="hidden w-full table-fixed border-collapse text-left text-sm md:table">
					<caption class="sr-only">{m['stats.recent.table']()}</caption>
					<thead class="border-b border-slate-200 text-xs text-slate-500">
						<tr>
							<th scope="col" class="w-[28%] pb-2 pr-3 font-medium">{m['stats.recent.book']()}</th>
							<th scope="col" class="w-[12%] pb-2 pr-3 font-medium">{m['stats.recent.started']()}</th>
							<th scope="col" class="w-[12%] pb-2 pr-3 font-medium">{m['stats.recent.last_read']()}</th>
							<th scope="col" class="w-[16%] pb-2 pr-3 font-medium">{m['stats.recent.time']()}</th>
							<th scope="col" class="w-[22%] pb-2 pr-3 font-medium">{m['stats.recent.progress']()}</th>
							<th scope="col" class="w-[10%] pb-2 font-medium"><span class="sr-only">{m['stats.recent.compare']()}</span></th>
						</tr>
					</thead>
					<tbody>
						{#each books as book (book.book_id)}
							<tr class="border-b border-slate-100 align-middle last:border-0">
								<td class="py-3 pr-3">
									<div class="flex min-w-0 items-center gap-3">
										<a href={`/books/${book.book_id}`} tabindex="-1" aria-hidden="true" class="recent-cover block w-9 shrink-0">
											<BookCover id={book.book_id} title={book.title} coverUrl={book.cover_url} size="xs" />
										</a>
										<div class="min-w-0">
											<a class="font-medium text-slate-900 underline-offset-2 hover:underline {focusRing}" href={`/books/${book.book_id}`}>{book.title}</a>
											<p class="mt-0.5 truncate text-xs text-slate-500">{authors(book)}</p>
										</div>
									</div>
								</td>
								<td class="py-3 pr-3 text-slate-600">
									{#if book.started_at === null}
										—
									{:else}
										<time datetime={book.started_at}>{formatDate(book.started_at)}</time>
									{/if}
								</td>
								<td class="py-3 pr-3 text-slate-600"><time datetime={book.last_read}>{lastReadLabel(relativeLastRead(book.last_read, today))}</time></td>
								<td class="py-3 pr-3">
									<span class="font-medium text-slate-800">{formatDuration(book.active_seconds)}</span>
									{#if book.pages_turned !== null}<span class="mt-0.5 block text-xs text-slate-500">{m['stats.recent.pages']({ pages: localeNumber(book.pages_turned) })}</span>{/if}
									<div class="mt-1 h-1.5 overflow-hidden rounded-full bg-slate-100" aria-hidden="true"
										title={`${Math.round(sharePercent(book.active_seconds, maximumSeconds))}%`}>
										<div class="share-fill h-full rounded-full" style:width={`${sharePercent(book.active_seconds, maximumSeconds)}%`}></div>
									</div>
								</td>
								<td class="py-3 pr-3">
									<span title={book.latest_percentage !== null ? m['stats.recent.latest']({ percent: formatPercent(book.latest_percentage) }) : undefined}>{formatProgress(book)}</span>
									{#if formatProgressGain(book)}<span class="ml-1 text-xs text-slate-500">{formatProgressGain(book)}</span>{/if}
								</td>
								<td class="py-3">
									<button type="button" class="text-xs text-slate-600 underline underline-offset-2 hover:text-slate-900 {focusRing}"
										aria-label={m['stats.recent.compare_book']({ title: book.title })} aria-haspopup="dialog"
										onclick={(event) => openComparison(book, event.currentTarget)}>{m['stats.recent.compare']()}</button>
								</td>
							</tr>
						{/each}
					</tbody>
				</table>

				<ul class="space-y-3 md:hidden">
					{#each books as book (book.book_id)}
						<li class="rounded-md border border-slate-200 p-3">
							<div class="flex min-w-0 items-start gap-3">
								<a href={`/books/${book.book_id}`} tabindex="-1" aria-hidden="true" class="recent-cover block w-10 shrink-0">
									<BookCover id={book.book_id} title={book.title} coverUrl={book.cover_url} size="xs" />
								</a>
								<div class="min-w-0 flex-1">
									<a class="font-medium text-slate-900 underline-offset-2 hover:underline {focusRing}" href={`/books/${book.book_id}`}>{book.title}</a>
									<p class="mt-0.5 text-xs text-slate-500">{authors(book)}</p>
									<dl class="mt-2 grid grid-cols-2 gap-x-3 gap-y-1 text-xs text-slate-600">
										<div><dt class="sr-only">{m['stats.recent.started']()}</dt><dd>{book.started_at === null ? '—' : formatDate(book.started_at)}</dd></div>
										<div><dt class="sr-only">{m['stats.recent.last_read']()}</dt><dd>{lastReadLabel(relativeLastRead(book.last_read, today))}</dd></div>
										<div><dt class="sr-only">{m['stats.recent.time']()}</dt><dd>{formatDuration(book.active_seconds)}</dd></div>
										<div><dt class="sr-only">{m['stats.recent.progress']()}</dt><dd>{formatProgress(book)} <span class="text-slate-500">{formatProgressGain(book)}</span></dd></div>
										{#if book.pages_turned !== null}<div class="col-span-2 text-slate-500">{m['stats.recent.pages']({ pages: localeNumber(book.pages_turned) })}</div>{/if}
									</dl>
									<button type="button" class="mt-1 text-xs text-slate-600 underline underline-offset-2 hover:text-slate-900 {focusRing}"
										aria-label={m['stats.recent.compare_book']({ title: book.title })} aria-haspopup="dialog"
										onclick={(event) => openComparison(book, event.currentTarget)}>{m['stats.recent.compare']()}</button>
									<div class="mt-2 h-1.5 overflow-hidden rounded-full bg-slate-100" aria-hidden="true"
										title={`${Math.round(sharePercent(book.active_seconds, maximumSeconds))}%`}>
										<div class="share-fill h-full rounded-full" style:width={`${sharePercent(book.active_seconds, maximumSeconds)}%`}></div>
									</div>
								</div>
							</div>
						</li>
					{/each}
				</ul>
			{/if}

			<RecentMilestones milestones={data.milestones} />
		</div>
	{/if}
	{#if comparisonBook}
		<RecentBookComparison book={comparisonBook} {unit} {anchor} onclose={closeComparison} />
	{/if}
</section>


<style>
	.share-fill {
		background: var(--chart-accent);
	}
	:global(.recent-cover .generated-cover) {
		background: #fff;
	}
	:global(.recent-cover .generated-cover .cover-title),
	:global(.recent-cover .generated-cover .cover-author),
	:global(.recent-cover .generated-cover .cover-series),
	:global(.recent-cover .generated-cover .cover-subtitle) {
		color: #0f172a;
	}
</style>
