<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { translate } from '#lib/paging/translate.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { heapErrorKey } from './results.js';
	import type { ScanController } from './scan.svelte.js';

	let { controller }: { controller: ScanController } = $props();

	const scan = $derived(controller.scan);
</script>

{#snippet summary()}
	{#if scan}
		<ul class="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-sm" data-testid="bh4-scan-summary">
			<li>{m['bh4.scan.added']({ count: scan.added })}</li>
			<li>{m['bh4.scan.updated']({ count: scan.updated })}</li>
			<li>{m['bh4.scan.removed']({ count: scan.removed })}</li>
			<li>{m['bh4.scan.duplicates']({ count: scan.duplicates })}</li>
			<li>{m['bh4.scan.invalid']({ count: scan.invalid })}</li>
			<li>{m['bh4.scan.skipped']({ count: scan.skipped })}</li>
			<li>{m['bh4.scan.in_progress']({ count: scan.in_progress })}</li>
		</ul>
	{/if}
{/snippet}

<div class="mt-3 empty:mt-0" data-testid="bh4-scan-status">
	{#if controller.state === 'running' || controller.state === 'starting'}
		<p class="text-sm text-slate-600">{m['bh4.scan.running_detail']()}</p>
	{:else if controller.state === 'completed'}
		<AppMessage kind="success" dismissable onclose={() => controller.dismiss()}>
			<div class="min-w-0 flex-1">
				<p class="text-sm font-medium">{m['bh4.scan.completed']()}</p>
				{@render summary()}
			</div>
		</AppMessage>
	{:else if controller.state === 'failed'}
		<AppMessage kind="error" action={{ label: m['admin.retry'](), onclick: () => controller.start() }}>
			<div class="min-w-0 flex-1">
				<p>{m['bh4.scan.failed']()}{#if scan?.error}: {scan.error}{/if}</p>
				{@render summary()}
			</div>
		</AppMessage>
	{:else if controller.state === 'error'}
		<AppMessage kind="error" inline message={translate(heapErrorKey(controller.error, 'scan'))}
			action={{ label: m['admin.retry'](), onclick: () => controller.retry() }} />
	{:else if controller.state === 'stalled'}
		<AppMessage kind="warning" inline message={m['bh4.scan.stalled']()}
			action={{ label: m['bh4.scan.check_again'](), onclick: () => controller.retry() }} />
	{/if}
</div>
