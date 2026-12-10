<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { panelClass } from '#lib/admin/ui.js';
	import UploadsHistory from '#lib/admin/UploadsHistory.svelte';
	import PendingReview from '#lib/admin/PendingReview.svelte';
	import UploadLimits from '#lib/admin/UploadLimits.svelte';

	type Tab = 'history' | 'review' | 'limits';
	const tabs: { id: Tab; label: () => string }[] = [
		{ id: 'history', label: () => m['uploads.tab.history']() },
		{ id: 'review', label: () => m['uploads.tab.review']() },
		{ id: 'limits', label: () => m['uploads.tab.limits']() }
	];

	let tab = $state<Tab>('history');

	function onkeydown(event: KeyboardEvent) {
		if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
		const index = tabs.findIndex((item) => item.id === tab);
		let next = index;
		if (event.key === 'ArrowLeft') next = (index - 1 + tabs.length) % tabs.length;
		if (event.key === 'ArrowRight') next = (index + 1) % tabs.length;
		if (event.key === 'Home') next = 0;
		if (event.key === 'End') next = tabs.length - 1;
		event.preventDefault();
		tab = tabs[next].id;
		document.getElementById(`uploads-tab-${tab}`)?.focus();
	}
</script>

<svelte:head>
	<title>{m['uploads.title']()} · {m['common.app_name']()}</title>
</svelte:head>

<section class="space-y-6" aria-labelledby="uploads-heading">
	<h1 id="uploads-heading" class="sr-only">{m['uploads.title']()}</h1>

	<div id="uploads-tablist" role="tablist" tabindex="-1" aria-label={m['uploads.title']()} class="flex flex-wrap gap-1 border-b border-slate-200" {onkeydown}>
		{#each tabs as item (item.id)}
			<button
				id={`uploads-tab-${item.id}`}
				type="button"
				role="tab"
				aria-selected={tab === item.id}
				aria-controls={`uploads-panel-${item.id}`}
				tabindex={tab === item.id ? 0 : -1}
				class="rounded-t-md px-3 py-2 text-sm font-medium {tab === item.id
					? 'border-b-2 border-emerald-600 text-emerald-800'
					: 'text-slate-600 hover:text-slate-900'}"
				onclick={() => (tab = item.id)}
			>{item.label()}</button>
		{/each}
	</div>

	{#if tab === 'history'}
		<div id="uploads-panel-history" role="tabpanel" aria-labelledby="uploads-tab-history" class={panelClass}>
			<UploadsHistory />
		</div>
	{:else if tab === 'review'}
		<div id="uploads-panel-review" role="tabpanel" aria-labelledby="uploads-tab-review" class={panelClass}>
			<PendingReview />
		</div>
	{:else}
		<div id="uploads-panel-limits" role="tabpanel" aria-labelledby="uploads-tab-limits" class={panelClass}>
			<UploadLimits />
		</div>
	{/if}
</section>
