<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Paperclip from '@lucide/svelte/icons/paperclip';
	import Send from '@lucide/svelte/icons/send';
	import X from '@lucide/svelte/icons/x';
	import Clock from '@lucide/svelte/icons/clock';
	import MessageSquareText from '@lucide/svelte/icons/message-square-text';
	import Sparkles from '@lucide/svelte/icons/sparkles';
	import Loader from '@lucide/svelte/icons/loader-circle';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { untilText, templateVariables, renderReply } from '#lib/format.js';
	import type { CannedResponse, Conversation, Template } from '#lib/types.js';
	import SavedReplyPicker from './SavedReplyPicker.svelte';
	import { Button, buttonVariants } from '#lib/components/ui/button/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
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

	// Saved replies: "/shortcut" at the caret opens the picker.
	let replies = $state<CannedResponse[]>([]);
	let slash = $state<{ start: number; query: string } | null>(null);
	let followUp = $state<CannedResponse | null>(null);
	let textarea: HTMLTextAreaElement | null = $state(null);
	let picker: SavedReplyPicker | undefined = $state();

	$effect(() => {
		pb.collection('canned_responses')
			.getFullList<CannedResponse>({ sort: 'shortcut' })
			.then((r) => (replies = r))
			.catch(() => {});
	});

	function detectSlash() {
		const el = textarea;
		if (!el) return;
		const before = body.slice(0, el.selectionStart ?? body.length);
		const m = /(^|\s)\/([a-z0-9_-]*)$/.exec(before);
		slash = m ? { start: before.length - m[2].length - 1, query: m[2] } : null;
	}

	function pickReply(r: CannedResponse) {
		if (!slash) return;
		const el = textarea;
		const end = el?.selectionStart ?? body.length;
		const text = renderReply(r.body, { contact: conversation.expand?.contact, agent: auth.user });
		body = body.slice(0, slash.start) + text + body.slice(end);
		const caret = slash.start + text.length;
		slash = null;
		followUp = r.add_tags?.length || r.set_status ? r : null;
		requestAnimationFrame(() => {
			el?.focus();
			el?.setSelectionRange(caret, caret);
		});
	}

	function openPicker() {
		const el = textarea;
		const at = el?.selectionStart ?? body.length;
		const pad = at > 0 && !/\s/.test(body[at - 1]) ? ' ' : '';
		body = body.slice(0, at) + pad + '/' + body.slice(at);
		const caret = at + pad.length + 1;
		requestAnimationFrame(() => {
			el?.focus();
			el?.setSelectionRange(caret, caret);
			detectSlash();
		});
	}

	// After sending, a saved reply may add tags and set the status.
	async function applyFollowUp(r: CannedResponse) {
		try {
			if (r.add_tags?.length) {
				const tags = [...new Set([...(conversation.tags ?? []), ...r.add_tags])];
				await pd(`/conversations/${conversation.id}/tags`, { body: { tags } });
			}
			if (r.set_status) await pd(`/conversations/${conversation.id}/status`, { body: { status: r.set_status } });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	// Copilot: AI help with writing. Nothing is sent until the agent sends it.
	let thinking = $state(false);
	let undo = $state<string | null>(null);
	let summary = $state('');
	let summaryOpen = $state(false);

	async function copilot(action: 'suggest' | 'rewrite' | 'translate' | 'summarize', option = '') {
		if (thinking) return;
		thinking = true;
		try {
			const r = await pd<{ text: string }>(`/conversations/${conversation.id}/copilot`, { body: { action, text: body, option } });
			if (action === 'summarize') {
				summary = r.text;
				summaryOpen = true;
			} else {
				undo = body;
				body = r.text;
				followUp = null;
				requestAnimationFrame(() => textarea?.focus());
			}
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			thinking = false;
		}
	}

	function rewriteCustom() {
		const how = prompt('How should the reply be rewritten?', 'Mention that we are closed on Sundays');
		if (how?.trim()) copilot('rewrite', how.trim());
	}

	async function addSummaryNote() {
		try {
			await pd(`/conversations/${conversation.id}/messages`, { body: { body: 'Summary:' + String.fromCharCode(10) + summary, note: true } });
			summaryOpen = false;
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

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
			undo = null;
			if (followUp) {
				const r = followUp;
				followUp = null;
				await applyFollowUp(r);
			}
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			sending = false;
		}
	}

	function onKey(e: KeyboardEvent) {
		if (slash && picker?.key(e)) {
			e.preventDefault();
			return;
		}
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

	<div class="relative">
		{#if slash}
			<SavedReplyPicker bind:this={picker} {replies} query={slash.query} onpick={pickReply} onclose={() => (slash = null)} />
		{/if}
		<Textarea
			bind:ref={textarea}
			bind:value={body}
			onkeydown={onKey}
			oninput={detectSlash}
			onclick={detectSlash}
			onblur={() => setTimeout(() => (slash = null), 150)}
			disabled={closed}
			rows={3}
			class="max-h-60 resize-none bg-background"
			placeholder={mode === 'note' ? 'Write a note only your team sees' : 'Write a reply (Ctrl+Enter to send, / for saved replies)'}
		/>
	</div>
	{#if followUp && body.trim()}
		<p class="text-muted-foreground mt-1 text-xs">
			After sending: {[followUp.add_tags?.length ? 'add ' + followUp.add_tags.join(', ') : '', followUp.set_status ? 'set ' + followUp.set_status : ''].filter(Boolean).join(' and ')}.
			<button class="underline" onclick={() => (followUp = null)}>Skip</button>
		</p>
	{/if}
	<div class="mt-2 flex items-center gap-2">
		<input bind:this={fileInput} type="file" multiple class="hidden" onchange={pick} />
		<Button variant="ghost" size="icon-sm" aria-label="Attach files" disabled={closed} onclick={() => fileInput?.click()}>
			<Paperclip />
		</Button>
		<Button variant="ghost" size="icon-sm" aria-label="Insert a saved reply" title="Saved replies (/)" disabled={closed} onclick={openPicker}>
			<MessageSquareText />
		</Button>
		<DropdownMenu.Root>
			<DropdownMenu.Trigger
				class={buttonVariants({ variant: 'ghost', size: 'icon-sm' })}
				aria-label="AI copilot"
				title="AI copilot"
				disabled={thinking}
			>
				{#if thinking}<Loader class="animate-spin" />{:else}<Sparkles />{/if}
			</DropdownMenu.Trigger>
			<DropdownMenu.Content side="top" align="start" class="w-56">
				<DropdownMenu.Item disabled={closed} onSelect={() => copilot('suggest')}>{body.trim() ? 'Finish my reply' : 'Suggest a reply'}</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Label class="text-muted-foreground text-xs font-normal">Rewrite</DropdownMenu.Label>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('rewrite', 'friendly')}>Friendlier</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('rewrite', 'shorter')}>Shorter</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('rewrite', 'formal')}>More formal</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('rewrite', 'fix')}>Fix spelling and grammar</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={rewriteCustom}>Custom…</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Label class="text-muted-foreground text-xs font-normal">Translate</DropdownMenu.Label>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('translate')}>To the customer's language</DropdownMenu.Item>
				<DropdownMenu.Item disabled={!body.trim()} onSelect={() => copilot('translate', 'English')}>To English</DropdownMenu.Item>
				<DropdownMenu.Separator />
				<DropdownMenu.Item onSelect={() => copilot('summarize')}>Summarize the conversation</DropdownMenu.Item>
			</DropdownMenu.Content>
		</DropdownMenu.Root>
		{#if undo !== null}
			<button
				class="text-muted-foreground text-xs underline"
				onclick={() => {
					body = undo ?? '';
					undo = null;
				}}>Undo AI</button
			>
		{/if}
		<span class={cn('text-muted-foreground text-xs', body.length > MAX && 'text-destructive')}>
			{body.length > MAX * 0.8 ? `${body.length}/${MAX}` : ''}
		</span>
		<Button class="ml-auto" size="sm" disabled={!canSend} onclick={send}>
			<Send /> {mode === 'note' ? 'Add note' : 'Send'}
		</Button>
	</div>
</div>

<Dialog.Root bind:open={summaryOpen}>
	<Dialog.Content class="sm:max-w-lg">
		<Dialog.Header>
			<Dialog.Title>Conversation summary</Dialog.Title>
			<Dialog.Description>Written by the AI copilot. Check it before relying on it.</Dialog.Description>
		</Dialog.Header>
		<p class="bg-muted max-h-80 overflow-y-auto rounded p-3 text-sm whitespace-pre-wrap">{summary}</p>
		<Dialog.Footer>
			<Button variant="outline" onclick={() => navigator.clipboard.writeText(summary)}>Copy</Button>
			<Button onclick={addSummaryNote}>Add as private note</Button>
		</Dialog.Footer>
	</Dialog.Content>
</Dialog.Root>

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
