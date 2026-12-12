<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { formatDuration } from './api.js';
	import { deltaPercent, formatDeltaPercent, formatTimeDelta } from './recent-activity.js';

	export interface RecentSelection {
		active_seconds: number;
		books: number;
		session_count: number;
		active_days: number;
		avg_active_day_seconds: number;
		previous_active_seconds?: number | null;
	}

	interface Props {
		selection: RecentSelection;
	}
	let { selection }: Props = $props();
	const previous = $derived(selection.previous_active_seconds || null);
	const time = $derived(formatTimeDelta(selection.active_seconds, previous));
	const percent = $derived(previous === null ? null : deltaPercent(selection.active_seconds, previous));
</script>

<dl class="grid grid-cols-2 gap-x-6 gap-y-3 sm:grid-cols-3 lg:grid-cols-6" aria-label={m['stats.recent.summary']()}>
	<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(selection.active_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.total_time']()}</dt></div>
	<div><dd class="text-lg font-semibold text-slate-900">{selection.books}</dd><dt class="text-xs text-slate-500">{m['stats.recent.books']()}</dt></div>
	<div><dd class="text-lg font-semibold text-slate-900">{selection.session_count}</dd><dt class="text-xs text-slate-500">{m['stats.recent.sessions']()}</dt></div>
	<div><dd class="text-lg font-semibold text-slate-900">{selection.active_days}</dd><dt class="text-xs text-slate-500">{m['stats.recent.active_days']()}</dt></div>
	<div><dd class="text-lg font-semibold text-slate-900">{formatDuration(selection.avg_active_day_seconds)}</dd><dt class="text-xs text-slate-500">{m['stats.recent.average_day']()}</dt></div>
	<div data-testid="recent-time-delta">
		<dd class="text-lg font-semibold text-slate-900">
			{#if previous === null || time === null}
				<span class="text-sm font-normal text-slate-600">{m['stats.recent.no_previous']()}</span>
			{:else}
				<span class="tabular-nums">{time}</span>
				<span class="ml-1 text-sm font-normal text-slate-600">{formatDeltaPercent(percent)}</span>
			{/if}
		</dd>
		<dt class="text-xs text-slate-500">{m['stats.recent.time_delta']()}</dt>
	</div>
</dl>
