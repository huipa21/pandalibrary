<script lang="ts">
	import { tick, type Snippet } from 'svelte';

	interface TriggerProps {
		expanded: boolean;
		controls: string;
		toggle: () => void;
	}

	interface Props {
		/** DOM id of the popover panel, referenced by the trigger's aria-controls. */
		popoverId: string;
		label: string;
		panelClass?: string;
		trigger: Snippet<[TriggerProps]>;
		children: Snippet;
	}

	let { popoverId, label, panelClass = '', trigger, children }: Props = $props();

	let open = $state(false);
	let root = $state<HTMLDivElement | null>(null);

	async function setOpen(next: boolean, returnFocus = false) {
		if (open === next) return;
		open = next;
		if (next) {
			window.dispatchEvent(new CustomEvent('pandalibrary:header-menu-open', { detail: popoverId }));
			await tick();
			root?.querySelector<HTMLElement>('.help-popover-panel')?.focus();
		} else if (returnFocus) {
			await tick();
			root?.querySelector<HTMLElement>('button')?.focus();
		}
	}

	function toggle() {
		void setOpen(!open);
	}

	function onOtherMenu(event: Event) {
		if ((event as CustomEvent<string>).detail !== popoverId) void setOpen(false);
	}

	function onDocumentPointerDown(event: PointerEvent) {
		if (open && !root?.contains(event.target as Node)) void setOpen(false);
	}

	function onFocusOut(event: FocusEvent) {
		if (open && !root?.contains(event.relatedTarget as Node | null)) void setOpen(false);
	}

	function onKeyDown(event: KeyboardEvent) {
		if (!open) return;
		if (event.key === 'Escape') {
			event.preventDefault();
			event.stopPropagation();
			void setOpen(false, true);
		}
	}

	$effect(() => {
		if (!open) return;
		const handleOpen = (event: Event) => onOtherMenu(event);
		window.addEventListener('pandalibrary:header-menu-open', handleOpen);
		return () => window.removeEventListener('pandalibrary:header-menu-open', handleOpen);
	});
</script>

<svelte:document onpointerdown={onDocumentPointerDown} onkeydown={onKeyDown} />

<div bind:this={root} class="header-menu" role="group" aria-label={label} onfocusout={onFocusOut}>
	{@render trigger({ expanded: open, controls: popoverId, toggle })}
	{#if open}
		<div
			id={popoverId}
			class={`header-menu-panel help-popover-panel ${panelClass}`}
			tabindex="-1"
			aria-label={label}
		>
			{@render children()}
		</div>
	{/if}
</div>
