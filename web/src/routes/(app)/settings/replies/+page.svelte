<script lang="ts">
	import { toast } from 'svelte-sonner';
	import Plus from '@lucide/svelte/icons/plus';
	import { pb, errorMessage } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { REPLY_VARIABLES } from '#lib/format.js';
	import type { CannedResponse } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Badge } from '#lib/components/ui/badge/index.js';
	import * as Dialog from '#lib/components/ui/dialog/index.js';

	type Form = { id: string; title: string; shortcut: string; body: string; shared: boolean; tags: string; set_status: CannedResponse['set_status'] };

	let replies = $state<CannedResponse[]>([]);
	let filter = $state('');
	let open = $state(false);
	let form = $state<Form>(blank());

	function blank(): Form {
		return { id: '', title: '', shortcut: '', body: '', shared: auth.isAdmin, tags: '', set_status: '' };
	}

	const shown = $derived(
		replies.filter((r) => !filter.trim() || `${r.title} ${r.shortcut} ${r.body}`.toLowerCase().includes(filter.trim().toLowerCase()))
	);
	const canEdit = (r: CannedResponse) => auth.isAdmin || r.owner === auth.user?.id;

	async function load() {
		try {
			replies = await pb.collection('canned_responses').getFullList<CannedResponse>({ sort: 'shortcut' });
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
	$effect(() => {
		load();
	});

	function edit(r?: CannedResponse) {
		form = r
			? { id: r.id, title: r.title, shortcut: r.shortcut, body: r.body, shared: !r.owner, tags: (r.add_tags ?? []).join(', '), set_status: r.set_status }
			: blank();
		open = true;
	}

	function slug(s: string) {
		return s.toLowerCase().normalize('NFD').replace(/[̀-ͯ]/g, '').replace(/[^a-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40);
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		const data = {
			title: form.title.trim(),
			shortcut: slug(form.shortcut || form.title),
			body: form.body,
			owner: form.shared && auth.isAdmin ? '' : auth.user?.id,
			add_tags: form.tags.split(',').map((t) => t.trim().toLowerCase()).filter(Boolean),
			set_status: form.set_status
		};
		try {
			if (form.id) await pb.collection('canned_responses').update(form.id, data);
			else await pb.collection('canned_responses').create(data);
			open = false;
			await load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function remove() {
		if (!form.id || !confirm('Delete this saved reply?')) return;
		try {
			await pb.collection('canned_responses').delete(form.id);
			open = false;
			await load();
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>Saved replies · PocketDesk</title></svelte:head>

<div class="max-w-4xl p-6">
	<div class="mb-4 flex items-center">
		<div>
			<h1 class="text-xl font-semibold">Saved replies</h1>
			<p class="text-muted-foreground text-sm">Type <kbd class="bg-muted rounded px-1">/</kbd> in the composer to insert one. Shared replies are managed by admins; your own are only yours.</p>
		</div>
		<Button class="ml-auto" size="sm" onclick={() => edit()}><Plus /> New reply</Button>
	</div>
	<Input class="mb-3 max-w-xs" placeholder="Filter…" bind:value={filter} />
	<div class="grid gap-2">
		{#each shown as r (r.id)}
			<button class="hover:bg-accent rounded-md border p-3 text-left disabled:opacity-100" disabled={!canEdit(r)} onclick={() => edit(r)}>
				<div class="flex items-center gap-2 text-sm">
					<code class="text-primary">/{r.shortcut}</code>
					<span class="font-medium">{r.title}</span>
					<span class="ml-auto flex gap-1">
						{#if r.set_status}<Badge variant="outline">then {r.set_status}</Badge>{/if}
						{#each r.add_tags ?? [] as t (t)}<Badge variant="outline">+{t}</Badge>{/each}
						<Badge variant="secondary">{r.owner ? 'Mine' : 'Shared'}</Badge>
					</span>
				</div>
				<p class="text-muted-foreground mt-1 line-clamp-2 text-sm whitespace-pre-wrap">{r.body}</p>
			</button>
		{:else}
			<p class="text-muted-foreground text-sm">{replies.length ? 'Nothing matches.' : 'No saved replies yet. Add the answers you type most often.'}</p>
		{/each}
	</div>
</div>

<Dialog.Root bind:open>
	<Dialog.Content class="sm:max-w-xl">
		<Dialog.Header><Dialog.Title>{form.id ? 'Edit saved reply' : 'New saved reply'}</Dialog.Title></Dialog.Header>
		<form class="grid gap-3" onsubmit={save}>
			<div class="grid gap-3 sm:grid-cols-[1fr_12rem]">
				<div class="grid gap-1"><Label for="t">Title</Label><Input id="t" required bind:value={form.title} placeholder="Shipping times" /></div>
				<div class="grid gap-1">
					<Label for="s">Shortcut</Label>
					<Input id="s" bind:value={form.shortcut} placeholder={slug(form.title) || 'shipping'} />
				</div>
			</div>
			<div class="grid gap-1">
				<Label for="b">Message</Label>
				<Textarea id="b" rows={6} required maxlength={4096} bind:value={form.body} placeholder={'Hi {{contact.first_name}}, we ship within 2 business days.'} />
				<p class="text-muted-foreground flex flex-wrap gap-1 text-xs">
					Variables:
					{#each REPLY_VARIABLES as v (v)}<button type="button" class="bg-muted rounded px-1 font-mono" onclick={() => (form.body += v)}>{v}</button>{/each}
				</p>
			</div>
			<div class="grid gap-3 sm:grid-cols-2">
				<div class="grid gap-1"><Label for="tags">Then add tags</Label><Input id="tags" bind:value={form.tags} placeholder="shipping, faq" /></div>
				<div class="grid gap-1">
					<Label for="st">Then set status</Label>
					<select id="st" class="border-input bg-background h-8 rounded-lg border px-2 text-sm" bind:value={form.set_status}>
						<option value="">Leave as is</option>
						<option value="open">Open</option>
						<option value="pending">Pending</option>
						<option value="resolved">Resolved</option>
					</select>
				</div>
			</div>
			{#if auth.isAdmin}
				<label class="flex items-center gap-2 text-sm"><input type="checkbox" bind:checked={form.shared} /> Shared with the whole team</label>
			{/if}
			<Dialog.Footer>
				{#if form.id}<Button type="button" variant="destructive" class="mr-auto" onclick={remove}>Delete</Button>{/if}
				<Button type="submit">Save</Button>
			</Dialog.Footer>
		</form>
	</Dialog.Content>
</Dialog.Root>
