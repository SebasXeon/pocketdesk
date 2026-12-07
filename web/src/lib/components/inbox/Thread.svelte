<script lang="ts">
	import { onDestroy, tick } from 'svelte';
	import Check from '@lucide/svelte/icons/check';
	import CheckCheck from '@lucide/svelte/icons/check-check';
	import Clock from '@lucide/svelte/icons/clock';
	import CircleAlert from '@lucide/svelte/icons/circle-alert';
	import Paperclip from '@lucide/svelte/icons/paperclip';
	import Bot from '@lucide/svelte/icons/bot';
	import Lock from '@lucide/svelte/icons/lock';
	import { pb, fileToken, errorMessage } from '#lib/pb.js';
	import { dateTime } from '#lib/format.js';
	import type { Message } from '#lib/types.js';
	import { cn } from '#lib/utils.js';

	let { conversationId }: { conversationId: string } = $props();
	// The parent replaces its conversation object on every update; only a
	// new id may reload and resubscribe, or status updates get lost.
	const convId = $derived(conversationId);

	const PAGE = 100;
	let messages = $state<Message[]>([]);
	let token = $state('');
	let error = $state('');
	let more = $state(false);
	let scroller: HTMLDivElement | undefined = $state();

	const expand = 'sender_user,sender_ai';

	async function load(id: string) {
		error = '';
		try {
			const res = await pb.collection('messages').getList<Message>(1, PAGE, {
				filter: pb.filter('conversation = {:id}', { id }),
				sort: '-created,-id',
				expand
			});
			if (id !== convId) return;
			messages = res.items.reverse();
			more = res.totalPages > 1;
			token = await fileToken();
			await tick();
			scroller?.scrollTo({ top: scroller.scrollHeight });
		} catch (err) {
			error = errorMessage(err);
		}
	}

	async function loadOlder() {
		const oldest = messages[0];
		if (!oldest) return;
		const res = await pb.collection('messages').getList<Message>(1, PAGE, {
			filter: pb.filter('conversation = {:id} && created < {:at}', { id: convId, at: oldest.created }),
			sort: '-created,-id',
			expand
		});
		messages = [...res.items.reverse(), ...messages];
		more = res.totalPages > 1;
	}

	function upsert(m: Message) {
		const i = messages.findIndex((x) => x.id === m.id);
		if (i >= 0) messages[i] = m;
		else messages = [...messages, m];
	}

	let unsubscribe: (() => Promise<void>) | undefined;
	$effect(() => {
		const id = convId;
		load(id);
		let stale = false;
		pb.collection('messages')
			.subscribe<Message>(
				'*',
				async (e) => {
					if (e.action === 'delete') {
						messages = messages.filter((m) => m.id !== e.record.id);
						return;
					}
					const atBottom = scroller ? scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 80 : true;
					upsert(e.record);
					if (e.record.attachments?.length) token = await fileToken();
					await tick();
					if (atBottom) scroller?.scrollTo({ top: scroller.scrollHeight, behavior: 'smooth' });
				},
				{ filter: pb.filter('conversation = {:id}', { id }), expand }
			)
			.then((u) => {
				if (stale) u();
				else unsubscribe = u;
			})
			.catch(() => {});
		return () => {
			stale = true;
			unsubscribe?.();
			unsubscribe = undefined;
		};
	});

	// Protected file tokens expire after a few minutes.
	const refresh = setInterval(async () => (token = await fileToken()), 90_000);
	onDestroy(() => clearInterval(refresh));

	function fileURL(m: Message, name: string) {
		return pb.files.getURL(m, name, { token });
	}

	function isImage(name: string) {
		return /\.(png|jpe?g|gif|webp)$/i.test(name);
	}

	function sender(m: Message) {
		if (m.sender_type === 'ai') return m.expand?.sender_ai?.name ?? 'AI agent';
		if (m.sender_type === 'user') return m.expand?.sender_user?.name || m.expand?.sender_user?.email || 'Agent';
		if (m.sender_type === 'system') return 'Automation';
		return '';
	}
</script>

<div bind:this={scroller} class="bg-canvas h-full overflow-y-auto px-4 py-3">
	{#if error}
		<p class="text-destructive text-sm">{error}</p>
	{/if}
	{#if more}
		<div class="mb-3 text-center">
			<button class="text-link text-xs underline" onclick={loadOlder}>Load older messages</button>
		</div>
	{/if}
	<ol class="mx-auto flex max-w-3xl flex-col gap-2">
		{#each messages as m (m.id)}
			{#if m.direction === 'activity'}
				<li class="text-muted-foreground my-1 text-center text-xs">{m.body} · {dateTime(m.created)}</li>
			{:else}
				<li class={cn('flex', m.direction === 'in' ? 'justify-start' : 'justify-end')}>
					<div
						class={cn(
							'max-w-[80%] rounded-lg border px-3 py-2 text-sm shadow-xs',
							m.direction === 'in' && 'bg-card',
							m.direction === 'out' && 'bg-primary/10 border-primary/20',
							m.direction === 'note' && 'bg-private border-warning/30'
						)}
					>
						{#if m.direction !== 'in'}
							<div class="text-muted-foreground mb-0.5 flex items-center gap-1 text-[11px] font-medium">
								{#if m.direction === 'note'}<Lock class="size-3" /> Private note ·{/if}
								{#if m.sender_type === 'ai'}<Bot class="size-3" />{/if}
								{sender(m)}
							</div>
						{/if}
						{#if m.kind === 'template'}
							<div class="text-muted-foreground mb-1 text-[11px]">Template</div>
						{/if}
						{#each m.attachments ?? [] as name (name)}
							{#if isImage(name) && token}
								<a href={fileURL(m, name)} target="_blank" rel="noopener">
									<img src={fileURL(m, name)} alt="Attachment" class="mb-1 max-h-64 rounded" loading="lazy" />
								</a>
							{:else if m.kind === 'audio' && token}
								<audio controls preload="none" src={fileURL(m, name)} class="mb-1 h-9 max-w-full"></audio>
							{:else if token}
								<a class="text-link mb-1 flex items-center gap-1 underline" href={fileURL(m, name)} target="_blank" rel="noopener">
									<Paperclip class="size-3.5" />{name}
								</a>
							{/if}
						{/each}
						{#if m.transcript}
							<p class="text-muted-foreground mb-1 border-l-2 pl-2 text-xs break-words whitespace-pre-wrap italic" title="Voice note transcript">“{m.transcript}”</p>
						{:else if m.kind === 'audio' && m.meta?.transcript_error}
							<p class="text-muted-foreground mb-1 text-[11px]" title={String(m.meta.transcript_error)}>Could not transcribe</p>
						{/if}
						{#if m.body}
							<p class="break-words whitespace-pre-wrap">{m.body}</p>
						{:else if !m.attachments?.length}
							<p class="text-muted-foreground italic">({m.kind} message)</p>
						{/if}
						<div class="text-muted-foreground mt-1 flex items-center justify-end gap-1 text-[10px]">
							<span title={dateTime(m.created)}>{new Date(m.created.replace(' ', 'T')).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })}</span>
							{#if m.direction === 'out'}
								{#if m.status === 'pending'}<Clock class="size-3" aria-label="Sending" />
								{:else if m.status === 'sent'}<Check class="size-3" aria-label="Sent" />
								{:else if m.status === 'delivered'}<CheckCheck class="size-3" aria-label="Delivered" />
								{:else if m.status === 'read'}<CheckCheck class="text-link size-3" aria-label="Read" />
								{:else if m.status === 'failed'}<CircleAlert class="text-destructive size-3" aria-label="Failed" />{/if}
							{/if}
						</div>
						{#if m.status === 'failed' && m.error}
							<p class="text-destructive mt-1 text-xs">{m.error}</p>
						{/if}
					</div>
				</li>
			{/if}
		{/each}
	</ol>
</div>
