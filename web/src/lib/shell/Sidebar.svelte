<script lang="ts">
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import * as m from '#lib/paraglide/messages.js';
	import { adminNavigationFor, homeNavigationFor, isActive, isAdminRoute, type NavigationItem } from '#lib/nav.js';
	import { requestDashboardConfigure } from '#lib/dashboard/configure.svelte.js';
	import SidebarShelves from './SidebarShelves.svelte';
	import Icon from '#lib/bookview/Icon.svelte';

	interface Props {
		role: string;
		pathname: string;
		/** Library navigation slot. */
		shelves?: Snippet;
		/** Bottom footer slot for build information. */
		footer?: Snippet;
		/** Account controls shown above the footer when the header cannot hold them. */
		account?: Snippet;
	}

	let { role, pathname, shelves, footer, account }: Props = $props();
	const adminMode = $derived(role === 'admin' && isAdminRoute(pathname));
	const entries = $derived(homeNavigationFor(role));
	const dashboardEntry = $derived(entries.filter((item) => item.id === 'dashboard'));
	const othersEntry = $derived(entries.filter((item) => item.id === 'others'));

	function configureDashboard(event: MouseEvent & { currentTarget: HTMLButtonElement }) {
		requestDashboardConfigure(event.currentTarget);
		if (pathname !== '/') void goto('/');
	}
</script>

{#snippet links(items: readonly NavigationItem[])}
	<ul class="mt-1 space-y-0.5">
		{#each items as item (item.id)}
			<li class="relative">
				<a class={item.id === 'dashboard' ? 'shell-link pr-9' : 'shell-link'} href={item.href} aria-current={isActive(item, pathname) ? 'page' : undefined}>
					<Icon name={item.icon} class="size-4.5 shrink-0" />
					{item.label()}
				</a>
				{#if item.id === 'dashboard'}
					<button type="button" class="sidebar-dots-button absolute top-1/2 right-1 -translate-y-1/2" aria-haspopup="dialog" aria-label={m['ux5.configure']()} title={m['ux5.configure']()} onclick={configureDashboard}>
						<svg aria-hidden="true" viewBox="0 0 20 20" class="size-4" fill="currentColor"><circle cx="10" cy="4" r="1.6" /><circle cx="10" cy="10" r="1.6" /><circle cx="10" cy="16" r="1.6" /></svg>
					</button>
				{/if}
			</li>
		{/each}
	</ul>
{/snippet}

<div class="flex min-h-0 flex-1 flex-col">
	<nav aria-label={adminMode ? m['admin.tabs.label']() : m['auth.navigation.label']()} class="flex min-h-0 flex-1 flex-col px-3 py-4">
		<div class="shell-scroll min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain">
			{#if adminMode}
				{@render links(adminNavigationFor(role))}
			{:else}
				{@render links(dashboardEntry)}
				<div class="border-t border-[color:var(--shell-border)]" role="presentation"></div>
				{#if shelves}
					{@render shelves()}
				{:else}
					<SidebarShelves {pathname} {role} />
				{/if}
				<div class="border-t border-[color:var(--shell-border)]" role="presentation"></div>
				{@render links(othersEntry)}
			{/if}
		</div>
		{#if role === 'admin'}
			<div class="mt-3 shrink-0" data-slot="sidebar-admin">
				<a class="shell-link" href={adminMode ? '/' : '/admin'}>
					<Icon name={adminMode ? 'arrow-left' : 'users'} class="size-4.5 shrink-0" />
					<span>{adminMode ? m['admin.exit_nav']() : m['admin.nav']()}</span>
				</a>
			</div>
		{/if}
	</nav>
	{@render account?.()}
	<footer class="shell-sidebar-footer shrink-0 border-t px-6 py-3 text-xs" data-slot="sidebar-footer">
		{@render footer?.()}
	</footer>
</div>
