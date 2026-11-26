<script lang="ts">
	import { Check, Play, RotateCcw, TrendingUp } from '@lucide/svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { milestoneMessage } from './recent-activity.js';
	import type { RecentMilestone, RecentMilestoneKind } from './recent-activity-types.js';

	interface Props {
		milestones: readonly RecentMilestone[];
	}
	let { milestones }: Props = $props();
	const icons: Record<RecentMilestoneKind, typeof Check> = {
		finished: Check, started: Play, returned: RotateCcw, progress: TrendingUp
	};
</script>

<section class="min-w-0 border-t border-slate-200 pt-4" aria-labelledby="recent-milestones-heading">
	<h3 id="recent-milestones-heading" class="text-sm font-semibold text-slate-800">{m['stats.recent.milestone.title']()}</h3>
	{#if milestones.length === 0}
		<p class="mt-2 text-sm text-slate-500">{m['stats.recent.milestone.empty']()}</p>
	{:else}
		<ul class="mt-2 divide-y divide-slate-100">
			{#each milestones as event (`${event.kind}-${event.book_id}-${event.at}-${event.percentage ?? ''}`)}
				{@const Icon = icons[event.kind]}
				<li class="flex items-start gap-2 py-2 text-sm">
					<Icon class="mt-0.5 h-4 w-4 shrink-0 text-slate-500" aria-hidden="true" />
					<div class="min-w-0 flex-1">
						<a class="text-slate-800 underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
							href={`/books/${event.book_id}`}>{milestoneMessage(event)}</a>
					</div>
					<time class="shrink-0 text-xs text-slate-500" datetime={event.date}>{event.date}</time>
				</li>
			{/each}
		</ul>
	{/if}
</section>
