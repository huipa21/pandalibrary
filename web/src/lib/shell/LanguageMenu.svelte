<script lang="ts">
	import * as m from '#lib/paraglide/messages.js';
	import { locales, type Locale } from '#lib/paraglide/runtime.js';
	import HeaderMenu from './HeaderMenu.svelte';
	import { browserLocale, supportedLanguages } from './languages.js';
	import Icon from '#lib/bookview/Icon.svelte';

	interface Props {
		onlocale: (locale: Locale) => void | Promise<void>;
		compact?: boolean;
	}

	let { onlocale, compact = false }: Props = $props();
	let currentLocale = $state<Locale>('en');
	let systemLocale = $state<Locale>('en');

	const languages = $derived(supportedLanguages());

	function onOpen() {
		currentLocale = locales.includes(document.documentElement.lang as Locale)
			? (document.documentElement.lang as Locale)
			: 'en';
		systemLocale = browserLocale(navigator.languages);
	}

	function selectLocale(locale: Locale, close: () => void) {
		if (locale === currentLocale) {
			close();
			return;
		}
		void onlocale(locale);
	}
</script>

<HeaderMenu menuId={compact ? 'language-menu-drawer' : 'language-menu-header'} popup="dialog" label={m['hm1.language.button']()} onopen={onOpen}>
	{#snippet trigger({ expanded, controls, popup, toggle, onkeydown })}
		<button
			type="button"
			class={compact ? 'shell-menu-row' : 'shell-icon-button size-9'}
			aria-label={m['hm1.language.button']()}
			title={m['hm1.language.button']()}
			aria-haspopup={popup}
			aria-expanded={expanded}
			aria-controls={controls}
			onclick={toggle}
			onkeydown={onkeydown}
		>
			<svg aria-hidden="true" viewBox="0 0 20 20" class="size-5" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round">
				<circle cx="10" cy="10" r="7.25" />
				<path d="M2.9 10h14.2M10 2.8c2 2 3 4.4 3 7.2s-1 5.2-3 7.2c-2-2-3-4.4-3-7.2s1-5.2 3-7.2Z" />
			</svg>
			{#if compact}<span>{m['hm1.language.button']()}</span>{/if}
		</button>
	{/snippet}
	{#snippet children(close)}
		<div class="language-menu" role="listbox" aria-label={m['hm1.language.button']()}>
			{#each languages as language (language.code)}
				<button
					type="button"
					role="option"
					aria-selected={language.code === currentLocale}
					class="language-option"
					onclick={() => selectLocale(language.code, close)}
				>
					<span class="language-check" aria-hidden="true">
						{#if language.code === currentLocale}
							<svg viewBox="0 0 20 20" class="size-4" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m4 10 4 4 8-8" /></svg>
						{:else}
							<Icon name="globe" class="size-4" />
						{/if}
					</span>
					<span class="language-native" lang={language.code}>{language.nativeName}</span>
					{#if language.code === systemLocale}
						<span class="language-system-tag">{m['hm1.language.system']()}</span>
					{/if}
				</button>
			{/each}
		</div>
	{/snippet}
</HeaderMenu>
