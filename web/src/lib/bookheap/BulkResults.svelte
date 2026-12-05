<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { translate } from '#lib/paging/translate.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import type { BulkKind, BulkOutcome } from './results.js';

	let { kind, outcome }: { kind: BulkKind; outcome: BulkOutcome } = $props();
</script>

<div class="mt-3 space-y-3" data-testid="bh4-bulk-results">
	{#key outcome.failures.length > 0}
		<AppMessage kind={outcome.failures.length > 0 ? 'error' : 'success'}>
			<div class="min-w-0 flex-1 space-y-1">
				<p class="text-sm">
					{kind === 'assign'
						? m['bh4.assign.result']({ ok: outcome.succeeded.length, failed: outcome.failures.length })
						: m['bh4.delete.result']({ ok: outcome.succeeded.length, failed: outcome.failures.length })}
				</p>
				{#if outcome.failures.length > 0}
					<ul class="max-h-60 space-y-1 overflow-y-auto" aria-label={m['bh4.result.failures']()}>
						{#each outcome.failures as failure (failure.id)}
							<li><span class="font-medium">{failure.title}</span>: {translate(failure.messageKey)}</li>
						{/each}
					</ul>
				{/if}
			</div>
		</AppMessage>
	{/key}
</div>
