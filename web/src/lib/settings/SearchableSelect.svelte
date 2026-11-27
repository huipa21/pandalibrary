<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';

	export interface SearchableOption {
		readonly value: string;
		readonly label: string;
		readonly hint?: string;
	}

	interface Props {
		id: string;
		label: string;
		value: string;
		options: SearchableOption[];
		onchange: (value: string) => void;
		placeholder?: string;
		disabled?: boolean;
	}

	let { id, label, value, options, onchange, placeholder = '', disabled = false }: Props = $props();

	let open = $state(false);
	let query = $state('');
	let active = $state(0);
	let input: HTMLInputElement | undefined = $state();
	let list: HTMLDivElement | undefined = $state();
	let selected = $derived(options.find((option) => option.value === value));

	function normalize(text: string): string {
		return text.trim().toLocaleLowerCase();
	}

	let filtered = $derived.by(() => {
		const needle = normalize(query);
		if (!needle) return options;
		return options.filter((option) =>
			normalize(`${option.label} ${option.hint ?? ''} ${option.value}`).includes(needle)
		);
	});

	$effect(() => {
		if (!open) {
			query = '';
			return;
		}
		active = Math.min(active, Math.max(0, filtered.length - 1));
	});

	$effect(() => {
		if (!open) return;
		const option = filtered[active];
		if (option) list?.querySelector<HTMLElement>(`[data-value="${CSS.escape(option.value)}"]`)?.scrollIntoView({ block: 'nearest' });
	});

	function openList() {
		if (disabled) return;
		open = true;
		query = '';
		active = Math.max(0, filtered.findIndex((option) => option.value === value));
		queueMicrotask(() => list?.querySelector<HTMLElement>(`[data-value="${CSS.escape(value)}"]`)?.scrollIntoView({ block: 'nearest' }));
	}

	function choose(option: SearchableOption) {
		onchange(option.value);
		open = false;
		query = '';
		input?.focus();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key === 'ArrowDown') {
			event.preventDefault();
			if (!open) openList();
			else active = Math.min(active + 1, filtered.length - 1);
		} else if (event.key === 'ArrowUp') {
			event.preventDefault();
			if (!open) openList();
			else active = Math.max(active - 1, 0);
		} else if (event.key === 'Enter' && open) {
			event.preventDefault();
			const option = filtered[active];
			if (option) choose(option);
		} else if (event.key === 'Escape' && open) {
			event.preventDefault();
			event.stopPropagation();
			open = false;
			query = '';
		} else if (event.key === 'Tab') {
			open = false;
			query = '';
		}
	}

	function onblur(event: FocusEvent) {
		if (event.relatedTarget instanceof Node && list?.contains(event.relatedTarget)) return;
		open = false;
		query = '';
	}
</script>

<div class="relative">
	<label class="block space-y-2 text-sm font-medium" for={id}>
		<span>{label}</span>
		<input
			{id}
			bind:this={input}
			class="w-full rounded-md border border-slate-300 bg-white px-3 py-2"
			role="combobox"
			aria-autocomplete="list"
			aria-expanded={open}
			aria-controls={`${id}-listbox`}
			aria-activedescendant={open && filtered[active] ? `${id}-option-${active}` : undefined}
			autocomplete="off"
			{disabled}
			{placeholder}
			value={open ? query : (selected?.label ?? '')}
			onfocus={openList}
			oninput={(event) => {
				query = event.currentTarget.value;
				open = true;
				active = 0;
			}}
			onkeydown={onkeydown}
			onblur={onblur}
		/>
	</label>
	{#if open}
		<div
			bind:this={list}
			id={`${id}-listbox`}
			class="absolute z-20 mt-1 max-h-64 w-full overflow-y-auto rounded-md border border-slate-300 bg-white py-1 shadow-lg"
			role="listbox"
		>
			{#each filtered as option, index (option.value)}
				<div
					id={`${id}-option-${index}`}
					class="cursor-pointer px-3 py-2 text-sm {index === active ? 'bg-emerald-50 text-emerald-900' : 'text-slate-800'}"
					data-value={option.value}
					role="option"
					aria-selected={option.value === value}
					tabindex="-1"
					onmousedown={(event) => event.preventDefault()}
					onclick={() => choose(option)}
					onkeydown={(event) => {
						if (event.key === 'Enter' || event.key === ' ') {
							event.preventDefault();
							choose(option);
						}
					}}
					onmousemove={() => (active = index)}
				>
					<span class="block">{option.label}</span>
					{#if option.hint}<span class="block text-xs text-slate-500">{option.hint}</span>{/if}
				</div>
			{:else}
				<p class="px-3 py-2 text-sm text-slate-600">{m['settings.search.no_matches']()}</p>
			{/each}
		</div>
	{/if}
</div>
