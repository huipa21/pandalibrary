<script lang="ts">
	import { showLoadingAfterDelay } from '#lib/ui/deferred.js';
	import { confirmAction } from '#lib/shell/confirmation.js';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onDestroy, tick, untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { getLocale } from '#lib/paraglide/runtime.js';
	import { CursorPager } from '#lib/paging/CursorPager.svelte.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { sectionHeadingClass } from '#lib/ui/section.js';
	import Icon from '../Icon.svelte';
	import { notifyBookStateChanged } from '../events.js';
	import { formatDuration, formatPercent } from '../format.js';
	import { formatDisplayDateTime, formatDisplayTime } from '#lib/display/preferences.svelte.js';
	import {
		MANUAL_SESSION_DEVICE, deleteBookSession, listBookSessions, type BookSession, type SessionRange
	} from '../log-api.js';
	import { changeTone, localDayKey, sessionRows } from './log-model.js';

	interface Props {
		bookId: number;
		timezone: string;
		refreshVersion: number;
		cycleCount: number;
	}

	let { bookId, timezone, refreshVersion, cycleCount }: Props = $props();
	const pager = new CursorPager<BookSession>();
	const ranges: readonly { value: SessionRange; label: () => string }[] = [
		{ value: 'all', label: () => m['bv8.range_all']() },
		{ value: '30d', label: () => m['bv8.range_30d']() },
		{ value: '90d', label: () => m['bv8.range_90d']() },
		{ value: 'year', label: () => m['bv8.range_year']() }
	];
	const locale = $derived(getLocale());
	const rawRange = $derived(page.url.searchParams.get('range'));
	const range = $derived(rangeFromUrl(rawRange));
	let expandedDays = $state<Set<string>>(new Set());
	const rows = $derived(sessionRows(pager.items, expandedDays, timezone, locale));
	const signedPercent = $derived(new Intl.NumberFormat(locale, { style: 'percent', signDisplay: 'always', maximumFractionDigits: 1 }));
	const countFormatter = $derived(new Intl.NumberFormat(locale));
	let total = $state(0);
	let deletePending = $state<string | null>(null);
	let deleteError = $state('');
	let rangeError = $state('');
	let heading = $state<HTMLHeadingElement | null>(null);
	let queryVersion = 0;
	let expandedKey = '';

	function rangeFromUrl(value: string | null): SessionRange {
		return value === '30d' || value === '90d' || value === 'year' ? value : 'all';
	}

	$effect(() => {
		const value = rawRange;
		if (value === null || ranges.some((option) => option.value === value)) return;
		const url = new URL(page.url.href);
		url.searchParams.set('range', 'all');
		untrack(() => void goto(url, { replace: true, reset: false }).catch((cause: unknown) => {
			console.error('Could not normalize the reading session range', cause);
			rangeError = m['bv8.sessions_error']();
		}));
	});

	$effect(() => {
		const targetBookId = bookId;
		const selectedRange = range;
		const selectedTimezone = timezone;
		refreshVersion;
		untrack(() => {
			const version = ++queryVersion;
			total = 0;
			deleteError = '';
			void pager.reset(async (cursor, signal) => {
				const result = await listBookSessions(targetBookId, {
					range: selectedRange, timezone: selectedTimezone, cursor, limit: 25, signal
				});
				if (!signal.aborted && version === queryVersion) total = result.total;
				return result;
			});
		});
		return () => {
			queryVersion += 1;
		};
	});

	// A new book or range starts with only the newest day open; later pages keep the reader's choice.
	$effect(() => {
		const items = pager.items;
		const key = `${bookId}:${range}`;
		if (items.length === 0 || key === expandedKey) return;
		expandedKey = key;
		expandedDays = new Set([localDayKey(items[0].started_at, timezone)]);
	});

	onDestroy(() => {
		pager.dispose();
	});

	function toggleDay(date: string) {
		const next = new Set(expandedDays);
		if (next.has(date)) next.delete(date);
		else next.add(date);
		expandedDays = next;
	}

	async function selectRange(next: SessionRange) {
		if (next === range) return;
		const url = new URL(page.url.href);
		url.searchParams.set('range', next);
		rangeError = '';
		try {
			await goto(url, { replace: true, reset: false });
		} catch (cause) {
			console.error('Could not change the reading session range', cause);
			rangeError = m['bv8.sessions_error']();
		}
	}

	function formatChange(change: number | null): string {
		if (change === null || Math.abs(change) < 0.0005) return m['bv8.no_data']();
		return signedPercent.format(change);
	}

	function sourceBadge(session: BookSession): string {
		if (session.device === MANUAL_SESSION_DEVICE) return 'MANUAL';
		return session.source === 'koreader' ? 'KO' : '';
	}

	function timestamp(session: BookSession): string {
		return formatDisplayDateTime(session.started_at);
	}

	async function remove(session: BookSession) {
		if (deletePending !== null) return;
		const when = timestamp(session);
		if (!await confirmAction(m['bv8.delete_confirm']({ date: when }))) return;
		const index = pager.items.findIndex((item) => item.id === session.id);
		if (index < 0) return;
		const version = queryVersion;
		const targetBookId = bookId;
		deletePending = session.id;
		deleteError = '';
		pager.items = pager.items.filter((item) => item.id !== session.id);
		total = Math.max(0, total - 1);
		await tick();
		heading?.focus();
		try {
			await deleteBookSession(targetBookId, session.id);
			notifyBookStateChanged(targetBookId);
		} catch (cause) {
			console.error('Could not delete a reading session', cause);
			if (version === queryVersion) {
				const restored = [...pager.items];
				restored.splice(Math.min(index, restored.length), 0, session);
				pager.items = restored;
				total += 1;
				deleteError = m['bv8.delete_failed']();
			} else {
				deleteError = m['bv8.delete_failed_other_range']();
			}
		} finally {
			deletePending = null;
		}
	}
</script>

<section class="min-w-0 overflow-hidden card" aria-labelledby="bv8-sessions-heading">
	<div class="space-y-4 p-5">
		<div class="flex flex-wrap items-baseline justify-between gap-2">
			<h2 id="bv8-sessions-heading" bind:this={heading} tabindex="-1" class={`${sectionHeadingClass} focus:outline-none`}>{m['bv8.sessions']()}</h2>
			<a href={`/books/${bookId}/activities/cycles`}
				class="inline-flex items-center gap-0.5 rounded text-xs font-medium text-emerald-700 underline-offset-4 hover:underline focus-visible:outline-2 focus-visible:outline-emerald-700">
				{m['bv8.cycles_link']({ count: countFormatter.format(cycleCount) })}
				<Icon name="chevron-right" class="size-3.5 shrink-0" />
			</a>
		</div>
		<div class="flex flex-wrap items-center justify-between gap-3">
			<p class="text-xs text-slate-500">{m['bv8.showing']({ shown: pager.items.length, total })}</p>
			<div class="flex flex-wrap gap-1 rounded-lg bg-slate-100 p-1 text-xs" role="group" aria-label={m['bv8.range']()}>
				{#each ranges as option (option.value)}
					<button type="button" aria-pressed={range === option.value}
						class={`rounded-md px-2 py-1.5 focus-visible:outline-2 focus-visible:outline-emerald-700 ${range === option.value ? 'bg-white font-semibold text-emerald-800 shadow-sm' : 'text-slate-600 hover:text-slate-900'}`}
						onclick={() => void selectRange(option.value)}>{option.label()}</button>
				{/each}
			</div>
		</div>
		{#if rangeError}<AppMessage kind="error" message={rangeError} />{/if}
		{#if deleteError}<AppMessage kind="error" message={deleteError} />{/if}
	</div>
	{#if pager.status === 'idle' || pager.status === 'loading'}
		<p use:showLoadingAfterDelay class="px-5 pb-5 text-sm text-slate-500" role="status">{m['bv8.sessions_loading']()}</p>
	{:else if pager.status === 'error'}
		<AppMessage kind="error" inline class="mx-5 mb-5" message={m['bv8.sessions_error']()}
			action={{ label: m['bv8.retry'](), onclick: () => pager.retry() }} />
	{:else if pager.items.length === 0}
		<p class="px-5 pb-5 text-sm text-slate-500">{m['bv8.sessions_empty']()}</p>
	{:else}
		<div class="max-h-[36rem] min-w-0 overflow-auto border-y border-slate-100">
			<table class="w-full min-w-max text-left text-xs">
				<thead class="sticky top-0 z-10 bg-slate-50 text-slate-500">
					<tr>
						<th scope="col" class="px-4 py-3 font-medium">{m['bv8.time']()}</th>
						<th scope="col" class="px-3 py-3 font-medium">{m['bv8.length']()}</th>
						<th scope="col" class="px-3 py-3 font-medium">{m['bv8.change']()}</th>
						<th scope="col" class="px-3 py-3 font-medium">{m['bv8.position']()}</th>
						<th scope="col" class="px-4 py-3 font-medium"><span class="sr-only">{m['bv8.actions']()}</span></th>
					</tr>
				</thead>
				<tbody>
					{#each rows as row}
						{#if row.kind === 'day'}
							<tr class="border-t border-slate-100 bg-slate-50">
								<td colspan="5" class="p-0">
									<button type="button" aria-expanded={row.expanded} onclick={() => toggleDay(row.date)}
										class="flex w-full items-center gap-2 px-4 py-2.5 text-left text-xs font-semibold text-slate-700 hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-emerald-700">
										<Icon name={row.expanded ? 'chevron-down' : 'chevron-right'} class="size-4 shrink-0 text-slate-500" />
										<span class="min-w-0 truncate">
											{row.sessions === 1
												? m['bv8.day_group_one']({ date: row.label, duration: formatDuration(row.seconds) })
												: m['bv8.day_group']({ date: row.label, sessions: countFormatter.format(row.sessions), duration: formatDuration(row.seconds) })}
										</span>
										<span class="sr-only">{row.expanded ? m['bv8.collapse_day']() : m['bv8.expand_day']()}</span>
									</button>
								</td>
							</tr>
						{:else}
							{@const session = row.session}
							{@const tone = changeTone(session.change)}
							{@const badge = sourceBadge(session)}
							<tr class="border-t border-slate-100 text-slate-700">
								<td class="whitespace-nowrap px-4 py-3">
									<span class="inline-flex items-center gap-1.5">
										{formatDisplayTime(session.started_at)}
										{#if badge}
											<span class="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-semibold tracking-wide text-slate-500"
												title={session.device} aria-label={m['bv8.source_badge']({ source: badge })}>{badge}</span>
										{/if}
									</span>
								</td>
								<td class="whitespace-nowrap px-3 py-3">{formatDuration(session.active_seconds)}</td>
								<td class={`whitespace-nowrap px-3 py-3 font-medium ${tone === 'positive' ? 'text-emerald-700' : tone === 'negative' ? 'text-amber-700' : 'text-slate-500'}`}>{formatChange(session.change)}</td>
								<td class="px-3 py-3">
									{#if session.start_percentage !== null && session.end_percentage !== null}
										<div class="flex items-center gap-2">
											<div class="relative h-2 w-[100px] shrink-0 rounded-full bg-slate-100" role="img"
												aria-label={m['bv8.position_range']({ start: formatPercent(session.start_percentage, locale), end: formatPercent(session.end_percentage, locale) })}>
												<span class={`absolute h-full rounded-full ${tone === 'negative' ? 'bg-amber-500' : 'bg-emerald-500'}`}
													style:left={`${Math.min(session.start_percentage, session.end_percentage) * 100}%`}
													style:width={`${Math.abs(session.end_percentage - session.start_percentage) * 100}%`}></span>
											</div>
											<span class="w-10 shrink-0 text-right tabular-nums">{formatPercent(session.end_percentage, locale)}</span>
										</div>
									{:else}
										<span class="text-slate-400">{m['bv8.no_data']()}</span>
									{/if}
								</td>
								<td class="px-4 py-3">
									<button type="button" class="rounded p-1 text-slate-500 hover:bg-red-50 hover:text-red-700 focus-visible:outline-2 focus-visible:outline-red-700 disabled:opacity-50"
										aria-label={m['bv8.delete_session']({ date: timestamp(session) })} disabled={deletePending !== null} onclick={() => void remove(session)}>
										<Icon name="trash" class="size-4" />
									</button>
								</td>
							</tr>
						{/if}
					{/each}
				</tbody>
			</table>
		</div>
		{#if pager.moreError}
			<AppMessage kind="error" inline class="mx-5 mt-4" message={m['bv8.load_more_failed']()} />
		{/if}
		{#if pager.hasMore}
			<div class="p-5">
				<button type="button" class="w-full rounded-lg border border-slate-300 px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 focus-visible:outline-2 focus-visible:outline-emerald-700 disabled:opacity-60"
					disabled={pager.loadingMore || deletePending !== null} onclick={() => pager.loadMore()}>
					{pager.loadingMore ? m['bv8.loading_more']() : pager.moreError ? m['bv8.retry']() : m['bv8.load_more']()}
				</button>
			</div>
		{/if}
	{/if}
</section>
