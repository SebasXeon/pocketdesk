<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Paperclip from '@lucide/svelte/icons/paperclip';
	import Send from '@lucide/svelte/icons/send';
	import X from '@lucide/svelte/icons/x';
	import Clock from '@lucide/svelte/icons/clock';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import { untilText, templateVariables } from '#lib/format.js';
	import type { Conversation, Template } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';
	import { cn } from '#lib/utils.js';

	let { conversation }: { conversation: Conversation } = $props();

	const MAX = 4096;
	let mode = $state<'reply' | 'note'>('reply');
	let body = $state('');
	let files = $state<File[]>([]);
	let sending = $state(false);
	let fileInput: HTMLInputElement | undefined = $state();
	let windowState = $state<{ open: boolean; expires_at: string | null } | null>(null);

	// Re-check the 24h window whenever the customer writes again.
	const convId = $derived(conversation.id);
	const lastInbound = $derived(conversation.last_inbound_at);
	$effect(() => {
		const id = convId;
		lastInbound;
		pd<{ open: boolean; expires_at: string | null }>(`/conversations/${id}/window`)
			.then((w) => (windowState = w))
			.catch(() => (windowState = null));
	});

	const closed = $derived(mode === 'reply' && windowState !== null && !windowState.open);
	const canSend = $derived(!sending && !closed && (body.trim() !== '' || files.length > 0) && body.length <= MAX);

	async function send() {
		if (!canSend) return;
		sending = true;
		try {
			const fd = new FormData();
			fd.append('body', body);
			fd.append('note', String(mode === 'note'));
			for (const f of files) fd.append('attachments', f);
			await pd(`/conversations/${conversation.id}/messages`, { body: fd });
			body = '';
			files = [];
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			sending = false;
		}
	}

	function onKey(e: KeyboardEvent) {
		if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
			e.preventDefault();
			send();
		}
	}

	function pick(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		files = [...files, ...Array.from(input.files ?? [])].slice(0, 10);
		input.value = '';
	}

	// Templates, for writing outside the 24h window.
	let templatesOpen = $state(false);
	let templates = $state<Template[]>([]);
	let chosen = $state<Template | null>(null);
	let params = $state<Record<string, string>>({});

	const bodyText = $derived(chosen?.components?.find((c) => c.type === 'BODY')?.text ?? '');
	const vars = $derived(templateVariables(bodyText));
	const preview = $derived(vars.reduce((t, v) => t.replaceAll(`{{${v}}}`, params[`body:${v}`] || `{{${v}}}`), bodyText));

	async function openTemplates() {
		templatesOpen = true;
		chosen = null;
		params = {};
		try {
			templates = await pb.collection('wa_templates').getFullList<Template>({
				filter: pb.filter('inbox = {:inbox} && status = "APPROVED"', { inbox: conversation.inbox }),
				sort: 'name'
			});
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function sendTemplate() {
		if (!chosen) return;
		sending = true;
		try {
			await pd(`/conversations/${conversation.id}/template`, {
				body: { template_id: chosen.id, params: $state.snapshot(params) }
			});
			templatesOpen = false;
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			sending = false;
		}
	}
</script>

<div class={cn('border-t p-3', mode === 'note' && 'bg-private')}>
	<Tabs.Root bind:value={mode}>
		<div class="mb-2 flex items-center gap-2">
			<Tabs.List class="h-8">
				<Tabs.Trigger value="reply" class="text-xs">Reply</Tabs.Trigger>
				<Tabs.Trigger value="note" class="text-xs">Private note</Tabs.Trigger>
			</Tabs.List>
			{#if mode === 'reply' && windowState?.open && windowState.expires_at}
				<span class="text-muted-foreground flex items-center gap-1 text-xs">
					<Clock class="size-3" /> Window closes in {untilText(windowState.expires_at)}
				</span>
			{/if}
		</div>
	</Tabs.Root>

	{#if closed}
		<div class="border-warning/40 bg-warning/10 mb-2 flex flex-wrap items-center gap-2 rounded-md border p-2 text-sm">
			<span class="flex-1">
				The 24-hour window is closed. WhatsApp only allows an approved template until the customer writes again.
			</span>
			<Button size="sm" variant="outline" onclick={openTemplates}>Send a template</Button>
		</div>
	{/if}

	{#if files.length}
		<ul class="mb-2 flex flex-wrap gap-1">
			{#each files as f, i (f.name + i)}
				<li class="bg-muted flex items-center gap-1 rounded px-2 py-0.5 text-xs">
					{f.name}
					<button aria-label="Remove {f.name}" onclick={() => (files = files.filter((_, j) => j !== i))}><X class="size-3" /></button>
				</li>
			{/each}
		</ul>
	{/if}

	<Textarea
		bind:value={body}
		onkeydown={onKey}
		disabled={closed}
		rows={3}
		class="max-h-60 resize-none bg-background"
		placeholder={mode === 'note' ? 'Write a note only your team sees' : 'Write a reply (Ctrl+Enter to send)'}
	/>
	<div class="mt-2 flex items-center gap-2">
		<input bind:this={fileInput} type="file" multiple class="hidden" onchange={pick} />
		<Button variant="ghost" size="icon-sm" aria-label="Attach files" disabled={closed} onclick={() => fileInput?.click()}>
			<Paperclip />
		</Button>
		<span class={cn('text-muted-foreground text-xs', body.length > MAX && 'text-destructive')}>
			{body.length > MAX * 0.8 ? `${body.length}/${MAX}` : ''}
		</span>
		<Button class="ml-auto" size="sm" disabled={!canSend} onclick={send}>
			<Send /> {mode === 'note' ? 'Add note' : 'Send'}
		</Button>
	</div>
</div>

<Dialog.Root bind:open={templatesOpen}>
	<Dialog.Content class="sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>Send a template</Dialog.Title>
			<Dialog.Description>Approved templates of this inbox. Sync them in the inbox settings.</Dialog.Description>
		</Dialog.Header>
		{#if templates.length === 0}
			<p class="text-muted-foreground text-sm">No approved templates yet.</p>
		{:else}
			<div class="grid max-h-40 gap-1 overflow-y-auto">
				{#each templates as t (t.id)}
					<button
						class={cn('hover:bg-accent rounded border px-2 py-1 text-left text-sm', chosen?.id === t.id && 'border-primary bg-accent')}
						onclick={() => {
							chosen = t;
							params = {};
						}}
					>
						{t.name} <span class="text-muted-foreground text-xs">{t.language} · {t.category}</span>
					</button>
				{/each}
			</div>
			{#if chosen}
				{#each vars as v (v)}
					<div class="grid gap-1">
						<Label for="var-{v}">Variable {v}</Label>
						<Input id="var-{v}" bind:value={params[`body:${v}`]} />
					</div>
				{/each}
				<p class="bg-muted rounded p-2 text-sm whitespace-pre-wrap">{preview}</p>
			{/if}
		{/if}
		<Dialog.Footer>
			<Button
				disabled={!chosen || sending || vars.some((v) => !params[`body:${v}`]?.trim())}
				onclick={sendTemplate}>Send template</Button
			>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>
