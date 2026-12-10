<script lang="ts">
	import { page } from '$app/state';
	import * as m from '#lib/paraglide/messages.js';
	import { deLocalizeHref } from '#lib/paraglide/runtime.js';
	import WordbooksCount from '#lib/wordbooks/WordbooksCount.svelte';

	const pathname = $derived(deLocalizeHref(page.url.pathname).replace(/\/+$/, '') || '/');
	const tabs = [
		{ id: 'wordbooks', href: '/others/wordbooks', label: () => m['wordbooks.nav']() },
		{ id: 'trash', href: '/others/trash', label: () => m['trash.nav']() }
	];
	const activeTab = $derived(tabs.find((tab) => pathname === tab.href || pathname.startsWith(`${tab.href}/`))?.id ?? 'wordbooks');
</script>

<div class="card px-2">
	<nav class="flex min-w-0 items-center gap-1 overflow-x-auto overflow-y-hidden" aria-label={m['others.tabs.label']()}>
		<ul class="flex shrink-0 items-stretch gap-1">
			{#each tabs as tab (tab.id)}
				{@const active = tab.id === activeTab}
				<li class="flex">
					<a
						class={[
							'flex items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-3 text-sm font-medium focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-emerald-600',
							active ? 'border-emerald-600 text-slate-900' : 'border-transparent text-slate-600 hover:text-slate-900'
						]}
						href={tab.href}
						aria-current={active ? 'page' : undefined}
					>{tab.label()}{#if tab.id === 'wordbooks'}<WordbooksCount quiet />{/if}</a>
				</li>
			{/each}
		</ul>
	</nav>
</div>
