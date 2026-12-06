<script lang="ts">
	import { toast } from 'svelte-sonner';
	import X from '@lucide/svelte/icons/x';
	import { pb, pd, errorMessage } from '#lib/pb.js';
	import { isBSUID, relativeTime } from '#lib/format.js';
	import type { Contact, Conversation, Identity } from '#lib/types.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import { Button } from '#lib/components/ui/button/index.js';

	let { conversation }: { conversation: Conversation } = $props();

	let contact = $state<Contact | null>(null);
	let identities = $state<Identity[]>([]);
	let previous = $state<Conversation[]>([]);
	let form = $state({ name: '', email: '', notes: '' });
	let tag = $state('');

	// Reload only when the contact or conversation changes, not on every
	// update of the conversation, or unsaved edits would be lost.
	const contactId = $derived(conversation.contact);
	const conversationId = $derived(conversation.id);
	$effect(() => {
		const id = contactId;
		const convId = conversationId;
		(async () => {
			try {
				const c = await pb.collection('contacts').getOne<Contact>(id);
				contact = c;
				form = { name: c.name, email: c.email, notes: c.notes };
				identities = await pb.collection('contact_identities').getFullList<Identity>({
					filter: pb.filter('contact = {:id}', { id })
				});
				const res = await pb.collection('conversations').getList<Conversation>(1, 10, {
					filter: pb.filter('contact = {:id} && id != {:conv}', { id, conv: convId }),
					sort: '-last_message_at'
				});
				previous = res.items;
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	const dirty = $derived(
		contact !== null && (form.name !== contact.name || form.email !== contact.email || form.notes !== contact.notes)
	);

	async function save() {
		if (!contact) return;
		try {
			contact = await pb.collection('contacts').update<Contact>(contact.id, $state.snapshot(form));
			toast.success('Contact saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function setTags(tags: string[]) {
		try {
			await pd(`/conversations/${conversation.id}/tags`, { body: { tags } });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	function addTag(e: SubmitEvent) {
		e.preventDefault();
		const t = tag.trim();
		if (!t) return;
		setTags([...(conversation.tags ?? []), t]);
		tag = '';
	}
</script>

<div class="flex h-full flex-col gap-4 overflow-y-auto p-4 text-sm">
	<section class="grid gap-2">
		<h3 class="font-semibold">Contact</h3>
		<div class="grid gap-1">
			<Label for="c-name">Name</Label>
			<Input id="c-name" bind:value={form.name} />
		</div>
		<div class="grid gap-1">
			<Label for="c-email">Email</Label>
			<Input id="c-email" type="email" bind:value={form.email} />
		</div>
		<div class="grid gap-1">
			<Label for="c-notes">Notes</Label>
			<Textarea id="c-notes" rows={3} bind:value={form.notes} />
		</div>
		{#if dirty}<Button size="sm" onclick={save}>Save contact</Button>{/if}
		{#if contact?.blocked}<Badge variant="destructive">Blocked</Badge>{/if}
	</section>

	<section class="grid gap-1">
		<h3 class="font-semibold">WhatsApp identities</h3>
		{#each identities as i (i.id)}
			<div class="flex items-center gap-2">
				<code class="truncate text-xs">{isBSUID(i.identifier) ? i.identifier : '+' + i.identifier}</code>
				<Badge variant="outline" class="text-[10px]">{isBSUID(i.identifier) ? 'BSUID' : 'Phone'}</Badge>
			</div>
		{:else}
			<p class="text-muted-foreground text-xs">None.</p>
		{/each}
		{#if identities.length && identities.every((i) => isBSUID(i.identifier))}
			<p class="text-muted-foreground text-xs">No phone number yet; replies go to the BSUID.</p>
		{/if}
	</section>

	<section class="grid gap-2">
		<h3 class="font-semibold">Tags</h3>
		<div class="flex flex-wrap gap-1">
			{#each conversation.tags ?? [] as t (t)}
				<Badge variant="secondary" class="gap-1">
					{t}
					<button aria-label="Remove tag {t}" onclick={() => setTags((conversation.tags ?? []).filter((x) => x !== t))}
						><X class="size-3" /></button
					>
				</Badge>
			{/each}
		</div>
		<form onsubmit={addTag}><Input placeholder="Add a tag" bind:value={tag} class="h-7" /></form>
	</section>

	<section class="grid gap-1">
		<h3 class="font-semibold">Previous conversations</h3>
		{#each previous as p (p.id)}
			<a href="/inbox/all/{p.id}" class="hover:bg-accent rounded px-1 py-0.5">
				<span class="text-muted-foreground text-xs">{relativeTime(p.last_message_at)} · {p.status}</span>
				<span class="block truncate">{p.last_message_preview}</span>
			</a>
		{:else}
			<p class="text-muted-foreground text-xs">None.</p>
		{/each}
		<a class="text-link text-xs underline" href="/contacts/{conversation.contact}">Open contact</a>
	</section>
</div>
