<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { filterControlClass } from './filter-styles.js';
	import type { CatalogEntity } from './types.js';

	/**
	 * Type-to-narrow facet picker: the text field filters the option list, and the
	 * first entry always clears the facet. Selecting an option reports its URL value.
	 */
	let {
		id,
		label,
		allLabel,
		value,
		options,
		disabled = false,
		onselect
	}: {
		id: string;
		label: string;
		allLabel: string;
		value: string;
		options: readonly CatalogEntity[];
		disabled?: boolean;
		onselect: (value: string) => void;
	} = $props();

	const listId = $derived(`${id}-options`);
	const allValue = '';

	let open = $state(false);
	let active = $state(0);
	/** `null` while the field is not being typed into, so it shows the current selection. */
	let typing = $state<string | null>(null);

	const selectedName = $derived(options.find((item) => String(item.id) === value)?.name ?? '');
	const text = $derived(typing ?? selectedName);
	const entries = $derived.by(() => {
		const query = (typing ?? '').trim().toLocaleLowerCase();
		const matches = query
			? options.filter((item) => item.name.toLocaleLowerCase().includes(query))
			: options;
		return [{ id: allValue, name: allLabel }, ...matches.map((item) => ({ id: String(item.id), name: item.name }))];
	});
	const activeId = $derived(open && entries[active] ? `${id}-option-${active}` : undefined);

	function openList() {
		if (disabled) return;
		open = true;
		typing = null;
		active = 0;
	}

	function closeList(restoreText = true) {
		open = false;
		if (restoreText) typing = null;
	}

	function choose(index: number) {
		const entry = entries[index];
		if (!entry) return;
		closeList();
		onselect(entry.id);
	}

	function oninput(event: Event) {
		const value = (event.currentTarget as HTMLInputElement).value;
		typing = value;
		open = true;
		const query = value.trim().toLocaleLowerCase();
		const hasMatch = query !== '' && options.some((item) => item.name.toLocaleLowerCase().includes(query));
		active = hasMatch ? 1 : 0;
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			if (!open) openList();
			else active = (active + 1) % entries.length;
			return;
		}
		if (event.key === 'ArrowUp') {
			event.preventDefault();
			if (!open) openList();
			else active = (active - 1 + entries.length) % entries.length;
			return;
		}
		if (event.key === 'Enter') {
			if (!open) return;
			event.preventDefault();
			choose(active);
			return;
		}
		if (event.key === 'Escape' && open) {
			event.preventDefault();
			event.stopPropagation();
			closeList();
		}
	}

	function onfocusout(event: FocusEvent) {
		const next = event.relatedTarget as Node | null;
		if (next && event.currentTarget && (event.currentTarget as Node).contains(next)) return;
		closeList();
	}
</script>

<div class="grid gap-1 text-sm font-medium" onfocusout={onfocusout}>
	<label class="grid gap-1" for={id}>
		<span>{label}</span>
		<input
			{id}
			type="text"
			class="{filterControlClass} w-full"
			role="combobox"
			aria-autocomplete="list"
			aria-expanded={open}
			aria-controls={listId}
			aria-activedescendant={activeId}
			autocomplete="off"
			value={text}
			placeholder={allLabel}
			{disabled}
			onfocus={openList}
			oninput={oninput}
			onkeydown={onkeydown}
			onclick={() => { if (!open) openList(); }}
		/>
	</label>
	{#if open}
		<ul id={listId} role="listbox" aria-label={label} class="max-h-48 overflow-y-auto rounded-md border border-slate-200 bg-white py-1 shadow-sm">
			{#each entries as entry, index (entry.id)}
				<li
					id={`${id}-option-${index}`}
					role="option"
					aria-selected={index === active}
					class="cursor-pointer truncate px-3 py-1.5 text-sm font-normal {index === active ? 'bg-slate-100 text-slate-900' : 'text-slate-700'}"
					onpointerdown={(event) => event.preventDefault()}
					onclick={() => choose(index)}
					onkeydown={(event) => {
						if (event.key !== 'Enter' && event.key !== ' ') return;
						event.preventDefault();
						choose(index);
					}}
					onpointerenter={() => { active = index; }}
				>
					{entry.name}
				</li>
			{/each}
			{#if entries.length === 1 && (typing ?? '').trim() !== ''}
				<li class="px-3 py-1.5 text-sm font-normal text-slate-500" role="presentation">{m['catalog.books.no_matches']()}</li>
			{/if}
		</ul>
	{/if}
</div>
