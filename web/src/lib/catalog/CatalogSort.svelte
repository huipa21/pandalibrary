<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import HeaderMenu from '#lib/shell/HeaderMenu.svelte';
	import { controlIconClass, iconControlClass } from './filter-styles.js';
	import type { BookSort } from './types.js';

	let { sort, hasSeriesFilter = false, onchange }: {
		sort: BookSort;
		hasSeriesFilter?: boolean;
		onchange: (sort: BookSort) => void;
	} = $props();

	const options = $derived.by(() => {
		const items: { value: BookSort; label: string }[] = [
			{ value: 'title', label: m['catalog.books.sort_title']() },
			{ value: 'title_desc', label: m['catalog.books.sort_title_desc']() },
			{ value: 'added', label: m['catalog.books.sort_added']() },
			{ value: 'read', label: m['catalog.books.sort_read']() }
		];
		if (hasSeriesFilter) items.push({ value: 'series', label: m['catalog.books.sort_series']() });
		return items;
	});
	const current = $derived(options.find((option) => option.value === sort)?.label ?? options[0].label);
</script>

<HeaderMenu menuId="catalog-sort" popup="menu" label={m['catalog.books.sort']()}>
	{#snippet trigger({ expanded, controls, popup, toggle, onkeydown })}
		<button
			id="sort-books"
			type="button"
			class={iconControlClass}
			aria-label={m['catalog.books.sort']()}
			title={`${m['catalog.books.sort']()} · ${current}`}
			aria-haspopup={popup}
			aria-expanded={expanded}
			aria-controls={controls}
			onclick={toggle}
			onkeydown={onkeydown}
		>
			<Icon name="arrow-down-up" class={controlIconClass} />
		</button>
	{/snippet}
	{#snippet children(close)}
		<div role="group" class="grid gap-0.5">
			{#each options as option (option.value)}
				<button
					type="button"
					role="menuitem"
					aria-current={sort === option.value ? 'true' : undefined}
					class="header-menu-item"
					onclick={() => {
						onchange(option.value);
						void close();
					}}
				>
					<span class="flex w-4 shrink-0 justify-center" aria-hidden="true">
						{#if sort === option.value}<Icon name="check" class="size-4" />{/if}
					</span>
					<span class="flex-1 text-start">{option.label}</span>
				</button>
			{/each}
		</div>
	{/snippet}
</HeaderMenu>
