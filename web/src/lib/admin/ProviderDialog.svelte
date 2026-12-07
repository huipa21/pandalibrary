<script lang="ts">
	import { untrack } from 'svelte';
	import * as m from '#lib/paraglide/messages.js';
	import { focusableWithin, nextTrappedFocus } from '#lib/shell/focus.js';
	import AppMessage from '#lib/ui/AppMessage.svelte';
	import { translate } from '#lib/paging/translate.js';
	import { checkSource, problemCode } from './api.js';
	import { buildProviderPatch, providerCapabilities, providerDraft, providerFieldErrorKey } from './form.js';
	import { providerName } from './provider-name.js';
	import type { ProviderPatch, ProviderSettings, SourceCheck, StageResult } from './types.js';
	import { focusRing, inputClass, primaryButton, secondaryButton } from './ui.js';
	import Icon from '#lib/bookview/Icon.svelte';
	import DialogCloseButton from '#lib/shell/DialogCloseButton.svelte';

	let {
		open,
		settings,
		onclose,
		onupdate
	}: {
		open: boolean;
		settings: ProviderSettings;
		onclose: () => void;
		onupdate?: (patch: ProviderPatch) => Promise<string | null>;
	} = $props();

	const MASKED_TOKEN = '************';

	let draft = $state(untrack(() => providerDraft(settings)));
	let tokenFocused = $state(false);
	let dialogElement = $state<HTMLDialogElement | null>(null);
	let busy = $state(false);
	let saving = $state(false);
	let error = $state('');
	let fieldError = $state<{ field: string; message: string } | null>(null);
	let checkResult = $state<SourceCheck | null>(null);

	const name = $derived(providerName(settings.provider));
	const checking = $derived(busy && !saving);
	const capabilities = $derived(providerCapabilities(settings.provider));
	const tokenDisabled = $derived(capabilities.token === 'none');
	const showMaskedToken = $derived(
		settings.has_token && !draft.clearToken && draft.token === '' && !tokenFocused
	);
	const tokenValue = $derived(draft.token !== '' ? draft.token : showMaskedToken ? MASKED_TOKEN : '');
	const showClearToken = $derived(!tokenDisabled && settings.has_token && !draft.clearToken);
	const toggleLabel = $derived(
		draft.enabled
			? m['admin.providers.disable_provider']({ name })
			: m['admin.providers.enable_provider']({ name })
	);
	const tokenPlaceholder = $derived(
		tokenDisabled
			? m['admin.providers.api_key_placeholder_none']()
			: capabilities.token === 'required'
				? m['admin.providers.api_key_placeholder_required']()
				: m['admin.providers.api_key_placeholder_optional']()
	);

	// The dialog is mounted per open, so the initial props are intentionally read once.
	const titleID = 'edit-provider-heading';

	$effect(() => {
		if (!open || !dialogElement) return;
		const dialog = dialogElement;
		const originalFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		dialog.showModal();
		dialog.querySelector<HTMLElement>('input')?.focus();
		return () => {
			if (dialog.open) dialog.close();
			if (originalFocus?.isConnected) originalFocus.focus();
		};
	});

	function edited() {
		error = '';
		fieldError = null;
	}

	function fieldErrorFor(field: string): string {
		return fieldError?.field === field ? fieldError.message : '';
	}

	function toggleEnabled() {
		draft.enabled = !draft.enabled;
		edited();
	}

	function inputPriority(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const digits = input.value.replace(/\D/g, '').slice(0, 5);
		input.value = digits;
		draft.priority = digits;
		edited();
	}

	function focusToken() {
		if (tokenDisabled) return;
		tokenFocused = true;
	}

	function blurToken() {
		tokenFocused = false;
	}

	function inputToken(event: Event) {
		draft.token = (event.currentTarget as HTMLInputElement).value;
		draft.clearToken = false;
		edited();
	}

	function clearToken() {
		draft.token = '';
		draft.clearToken = true;
		tokenFocused = false;
		edited();
	}

	async function run(action: () => Promise<string | null> | undefined) {
		busy = true;
		saving = true;
		try {
			const message = await action();
			if (message) error = message;
			else onclose();
		} finally {
			busy = false;
			saving = false;
		}
	}

	async function save(event: SubmitEvent) {
		event.preventDefault();
		if (busy) return;
		edited();
		const result = buildProviderPatch(settings, draft);
		if (!result.ok) {
			fieldError = { field: result.field, message: translate(providerFieldErrorKey(result.error)) };
			return;
		}
		await run(() => onupdate?.(result.patch));
	}

	function checkStages(check: SourceCheck): { label: string; result: StageResult }[] {
		return [
			{ label: translate('admin.providers.stage.network'), result: check.network },
			{ label: translate('admin.providers.stage.lookup'), result: check.lookup },
			{ label: translate('admin.providers.stage.cover'), result: check.cover }
		];
	}

	async function runCheck() {
		if (busy) return;
		busy = true;
		error = '';
		fieldError = null;
		checkResult = null;
		try {
			checkResult = await checkSource(settings.provider);
		} catch (cause) {
			error = translate('admin.providers.error.check_source', { code: problemCode(cause) });
		} finally {
			busy = false;
		}
	}

	function close() {
		if (!busy) onclose();
	}

	function cancel(event: Event) {
		event.preventDefault();
		close();
	}

	function onkeydown(event: KeyboardEvent) {
		if (event.key !== 'Tab') return;
		const target = nextTrappedFocus(focusableWithin(dialogElement), document.activeElement, event.shiftKey);
		if (target) {
			event.preventDefault();
			target.focus();
		}
	}
</script>

{#if open}
	<dialog
		bind:this={dialogElement}
		class="fixed inset-0 m-auto max-h-[90vh] w-[min(94vw,36rem)] overflow-y-auto rounded-lg bg-white p-6 text-slate-950 shadow-lg"
		aria-labelledby={titleID}
		aria-busy={busy}
		oncancel={cancel}
		{onkeydown}
	>
		<form class="grid gap-4" onsubmit={save} novalidate>
			<div class="flex flex-wrap items-start justify-between gap-4">
				<div class="flex min-w-0 items-center gap-2">
					<h2 id={titleID} class="truncate text-lg font-semibold">{name}</h2>
					<button
						type="button"
						role="switch"
						aria-checked={draft.enabled}
						aria-label={toggleLabel}
						aria-describedby={fieldErrorFor('enabled') ? 'provider-dialog-enabled-error' : undefined}
						title={toggleLabel}
						class={`inline-flex h-7 w-12 shrink-0 items-center rounded-full p-0.5 transition-colors disabled:opacity-60 ${draft.enabled ? 'bg-emerald-600' : 'bg-slate-300'} ${focusRing}`}
						disabled={busy}
						onclick={toggleEnabled}
					>
						<span
							class={`grid size-6 place-items-center rounded-full bg-white text-slate-700 shadow-sm transition-transform ${draft.enabled ? 'translate-x-5' : 'translate-x-0'}`}
						>
							<Icon name={draft.enabled ? 'check' : 'x'} class="size-3.5" />
						</span>
					</button>
				</div>

				<div class="flex flex-wrap items-start gap-3">
					<div class="grid gap-1">
						<label class="text-sm font-medium" for="provider-dialog-priority">{m['admin.providers.priority']()}</label>
						<input
							id="provider-dialog-priority"
							class={`${inputClass} w-28 tabular-nums`}
							type="text"
							inputmode="numeric"
							pattern="[0-9]*"
							maxlength={5}
							autocomplete="off"
							value={draft.priority}
							oninput={inputPriority}
							disabled={busy}
							aria-invalid={fieldErrorFor('priority') ? 'true' : undefined}
							aria-describedby={`provider-dialog-priority-hint${fieldErrorFor('priority') ? ' provider-dialog-priority-error' : ''}`}
						/>
						<p id="provider-dialog-priority-hint" class="text-xs text-slate-500">{m['admin.providers.priority_hint']()}</p>
						{#if fieldErrorFor('priority')}
							<p id="provider-dialog-priority-error" class="text-sm text-red-700">{fieldErrorFor('priority')}</p>
						{/if}
					</div>

					<DialogCloseButton label={m['common.close']()} disabled={busy} onclick={close} />
				</div>
			</div>

			{#if fieldErrorFor('enabled')}
				<p id="provider-dialog-enabled-error" class="text-sm text-red-700">{fieldErrorFor('enabled')}</p>
			{/if}

			<div class="grid gap-1">
				<label class="text-sm font-medium" for="provider-dialog-token">{m['admin.providers.api_key']()}</label>
				<div class="relative">
					<input
						id="provider-dialog-token"
						class={`${inputClass} w-full pr-10 disabled:cursor-not-allowed disabled:border-slate-200 disabled:bg-slate-100 disabled:text-slate-500 disabled:placeholder:text-slate-400`}
						type="text"
						autocomplete="off"
						spellcheck="false"
						value={tokenValue}
						placeholder={tokenPlaceholder}
						onfocus={focusToken}
						onblur={blurToken}
						oninput={inputToken}
						disabled={busy || tokenDisabled}
						aria-invalid={fieldErrorFor('token') ? 'true' : undefined}
						aria-describedby={fieldErrorFor('token') ? 'provider-dialog-token-error' : undefined}
					/>
					{#if showClearToken}
						<button
							type="button"
							class={`absolute right-1 top-1/2 grid size-8 -translate-y-1/2 place-items-center rounded-md text-slate-500 hover:bg-slate-100 hover:text-slate-900 disabled:opacity-60 ${focusRing}`}
							aria-label={m['admin.providers.api_key_clear']()}
							title={m['admin.providers.api_key_clear']()}
							disabled={busy}
							onclick={clearToken}
						>
							<Icon name="x" class="size-4" />
						</button>
					{/if}
				</div>
				{#if fieldErrorFor('token')}
					<p id="provider-dialog-token-error" class="text-sm text-red-700">{fieldErrorFor('token')}</p>
				{/if}
			</div>

			{#if capabilities.baseURL}
				<div class="grid gap-1">
					<label class="text-sm font-medium" for="provider-dialog-base-url">{m['admin.providers.base_url']()}</label>
					<input
						id="provider-dialog-base-url"
						class={`${inputClass} sm:max-w-md`}
						type="url"
						autocomplete="off"
						spellcheck="false"
						placeholder={capabilities.defaultBaseURL ?? ''}
						bind:value={draft.baseURL}
						oninput={edited}
						disabled={busy}
						aria-invalid={fieldErrorFor('base_url') ? 'true' : undefined}
						aria-describedby={`provider-dialog-base-url-hint${fieldErrorFor('base_url') ? ' provider-dialog-base-url-error' : ''}`}
					/>
					<p id="provider-dialog-base-url-hint" class="text-xs text-slate-500">
						{m['admin.providers.base_url_hint']({ default: capabilities.defaultBaseURL ?? '' })}
					</p>
					{#if fieldErrorFor('base_url')}
						<p id="provider-dialog-base-url-error" class="text-sm text-red-700">{fieldErrorFor('base_url')}</p>
					{/if}
				</div>
			{/if}

			{#if checkResult}
				{@const check = checkResult}
				<div class="grid gap-1.5 rounded-md bg-slate-50 p-3 text-sm" aria-live="polite">
					{#each checkStages(check) as stage (stage.label)}
						<div class="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
							<span class="w-16 shrink-0 font-medium">{stage.label}</span>
							<span class={stage.result.ok ? 'text-emerald-700' : 'text-red-700'}>
								{stage.result.ok ? translate('admin.providers.state.ok') : translate('admin.providers.state.failed')}
							</span>
							<code class="text-slate-600">{stage.result.code || '—'}</code>
							<span class="tabular-nums text-slate-500">{stage.result.rtt_ms} ms</span>
						</div>
					{/each}
					{#if check.recommended}
						<p class="text-slate-600">
							{translate('admin.providers.recommend')} · {translate('admin.providers.priority')}: {check.recommended_priority}
						</p>
					{/if}
				</div>
			{/if}

			{#if error}<AppMessage kind="error" message={error} />{/if}
			{#if fieldErrorFor('form')}<AppMessage kind="error" inline message={fieldErrorFor('form')} />{/if}

			<div class="flex flex-wrap items-center gap-2">
				<button type="button" class={secondaryButton} disabled={busy} onclick={() => void runCheck()}>
					{checking ? translate('admin.providers.check_running') : translate('admin.providers.check')}
				</button>
				<button type="button" class={`${secondaryButton} ml-auto`} disabled={busy} onclick={close}>
					{m['admin.cancel']()}
				</button>
				<button type="submit" class={primaryButton} disabled={busy}>
					{saving ? m['admin.providers.saving']() : m['admin.providers.save']()}
				</button>
			</div>
		</form>
	</dialog>
{/if}

<style>
	dialog::backdrop {
		background: rgb(15 23 42 / 0.6);
	}
</style>
