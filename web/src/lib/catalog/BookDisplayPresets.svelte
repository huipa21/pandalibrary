<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { coverDefaults } from './book-cover-defaults.svelte.js';
	import HeaderMenu from '#lib/shell/HeaderMenu.svelte';
	import {
		BOOK_DISPLAY_PRESETS,
		applyBookDisplayChoice,
		applyBookDisplayPreset,
		bookDisplay,
		currentBookDisplayChoice,
		screenClass,
		type BookDisplayPresetId
	} from './book-display.svelte.js';

	function presetLabel(id: BookDisplayPresetId): string {
		switch (id) {
			case 'small': return m['organize.cover_size_small']();
			case 'medium': return m['organize.cover_size_medium']();
			case 'big': return m['organize.cover_size_big']();
			case 'large': return m['organize.cover_size_large']();
		}
	}

	const activeChoice = $derived(currentBookDisplayChoice());
	const currentLabel = $derived(
		activeChoice === 'auto'
			? `${m['organize.cover_size_auto']()} · ${bookDisplay.size}px`
			: activeChoice === 'custom'
				? `${bookDisplay.size} × ${bookDisplay.spacing}px`
				: presetLabel(activeChoice)
	);
	const autoSize = $derived(coverDefaults[screenClass.value].size);
</script>

<HeaderMenu
	menuId="cover-size-menu"
	popup="dialog"
	label={m['organize.cover_size']()}
	panelClass="cover-size-menu"
>
	{#snippet trigger({ expanded, controls, popup, toggle, onkeydown })}
		<button
			type="button"
			class="control-button control-square"
			aria-label={m['organize.cover_size']()}
			title={`${m['organize.cover_size']()} · ${currentLabel}`}
			aria-haspopup={popup}
			aria-expanded={expanded}
			aria-controls={controls}
			onclick={toggle}
			onkeydown={onkeydown}
			data-book-display-presets
			data-cover-preset={activeChoice}
		>
			<span
				aria-hidden="true"
				class="block rounded-[2px] border border-current"
				style={`width: ${bookDisplay.size / 12}px; height: ${bookDisplay.size / 8}px`}
			></span>
		</button>
	{/snippet}
	{#snippet children(close)}
		<div role="listbox" aria-label={m['organize.cover_size']()} class="grid gap-0.5">
			{#each BOOK_DISPLAY_PRESETS as preset (preset.id)}
				<button
					type="button"
					role="option"
					aria-selected={activeChoice === preset.id}
					class="header-menu-item"
					onclick={() => {
						applyBookDisplayPreset(preset.id);
						close();
					}}
				>
					<span class="flex w-6 shrink-0 justify-center" aria-hidden="true">
						<span
							class="block rounded-[2px] border border-current"
							style={`width: ${preset.size / 12}px; height: ${preset.size / 8}px`}
						></span>
					</span>
					<span class="flex-1">{presetLabel(preset.id)}</span>
					<span class="text-xs tabular-nums text-slate-500">{preset.size}px</span>
				</button>
			{/each}
			<div class="header-menu-separator" role="presentation"></div>
			<button
				type="button"
				role="option"
				aria-selected={activeChoice === 'auto'}
				class="header-menu-item"
				onclick={() => {
					applyBookDisplayChoice('auto');
					close();
				}}
			>
				<span class="flex w-6 shrink-0 justify-center" aria-hidden="true">
					<span
						class="block rounded-[2px] border border-dashed border-current"
						style={`width: ${autoSize / 12}px; height: ${autoSize / 8}px`}
					></span>
				</span>
				<span class="flex-1">{m['organize.cover_size_auto']()}</span>
				<span class="text-xs tabular-nums text-slate-500">{autoSize}px</span>
			</button>
		</div>
	{/snippet}
</HeaderMenu>
