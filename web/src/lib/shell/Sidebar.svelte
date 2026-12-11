<script lang="ts">
	import type { Snippet } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { adminNavigationFor, homeNavigationFor, isActive, isAdminRoute, type NavigationItem } from '#lib/nav.js';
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
</script>

{#snippet links(items: readonly NavigationItem[])}
	<ul class="mt-1 space-y-0.5">
		{#each items as item (item.id)}
			<li>
				<a class="shell-link" href={item.href} aria-current={isActive(item, pathname) ? 'page' : undefined}>
					<Icon name={item.icon} class="size-4.5 shrink-0" />
					{item.label()}
				</a>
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
