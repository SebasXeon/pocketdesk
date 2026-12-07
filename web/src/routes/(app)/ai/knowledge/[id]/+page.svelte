<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { pb, errorMessage } from '#lib/pb.js';
	import type { AIAgent, KnowledgeItem } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import IndexStatusBadge from '#lib/components/ai/IndexStatusBadge.svelte';

	const id = $derived(page.params.id ?? '');
	let form = $state<KnowledgeItem | null>(null);
	let agents = $state<AIAgent[]>([]);
	let saving = $state(false);
	let dirty = $state(false);

	$effect(() => {
		const iid = id;
		pb.collection('knowledge_items')
			.getOne<KnowledgeItem>(iid)
			.then((it) => {
				form = it;
				dirty = false;
			})
			.catch((err) => toast.error(errorMessage(err)));
		pb.collection('ai_agents')
			.getFullList<AIAgent>({ sort: 'name', fields: 'id,name' })
			.then((a) => (agents = a))
			.catch(() => {});
		// Show indexing progress without touching what is being edited.
		pb.collection('knowledge_items').subscribe(iid, (e) => {
			if (!form || e.action !== 'update') return;
			const r = e.record as unknown as KnowledgeItem;
			form.index_status = r.index_status;
			form.index_error = r.index_error;
			form.chunk_count = r.chunk_count;
			form.indexed_at = r.indexed_at;
		}).catch(() => {});
		return () => pb.collection('knowledge_items').unsubscribe(iid).catch(() => {});
	});

	const words = $derived(form ? form.content.trim().split(/\s+/).filter(Boolean).length : 0);

	function toggleAgent(aid: string, on: boolean) {
		if (!form) return;
		const set = new Set(form.agents ?? []);
		if (on) set.add(aid);
		else set.delete(aid);
		form.agents = [...set];
		dirty = true;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		const f = $state.snapshot(form);
		saving = true;
		try {
			const r = await pb.collection('knowledge_items').update<KnowledgeItem>(id, { title: f.title.trim(), content: f.content, enabled: f.enabled, agents: f.agents ?? [] });
			form.index_status = r.index_status;
			dirty = false;
			toast.success(f.enabled ? 'Saved. Indexing…' : 'Saved');
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			saving = false;
		}
	}

	async function remove() {
		if (!confirm('Delete this snippet? Agents will no longer know it.')) return;
		try {
			await pb.collection('knowledge_items').delete(id);
			goto('/ai/knowledge');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>{form?.title ?? 'Snippet'} · PocketDesk</title></svelte:head>

{#if form}
	<form class="grid max-w-4xl gap-4 p-6" onsubmit={save} oninput={() => (dirty = true)}>
		<div class="flex items-center gap-3">
			<a href="/ai/knowledge" class="text-muted-foreground text-sm hover:underline">← Knowledge</a>
			<div class="ml-auto flex items-center gap-2">
				<IndexStatusBadge status={form.index_status} error={form.index_error} />
				<Switch id="en" bind:checked={form.enabled} onCheckedChange={() => (dirty = true)} /><Label for="en">Enabled</Label>
			</div>
		</div>
		{#if form.index_error}
			<p class="text-sm {form.index_status === 'failed' ? 'text-destructive' : 'text-muted-foreground'}">{form.index_error}</p>
		{/if}
		<Card.Root>
			<Card.Content class="grid gap-3 pt-6">
				<div class="grid gap-1">
					<Label for="title">Title</Label>
					<Input id="title" required maxlength={300} bind:value={form.title} placeholder="Shipping policy" />
					<p class="text-muted-foreground text-xs">Say what it covers; the title is searched and shown to the AI with every excerpt.</p>
				</div>
				<div class="grid gap-1">
					<Label for="content">Content (Markdown)</Label>
					<Textarea id="content" rows={22} class="font-mono text-sm" bind:value={form.content} placeholder={'## Delivery times\n\nWe ship within 2 business days…\n\n## Costs\n\nFree over 50 €…'} />
					<p class="text-muted-foreground text-xs">
						Use headings (##) to split topics: each section is searched on its own. Write facts plainly, as you would tell a new colleague.
						{words} words{form.chunk_count ? ` · ${form.chunk_count} chunks indexed` : ''}.
					</p>
				</div>
			</Card.Content>
		</Card.Root>
		<Card.Root>
			<Card.Header><Card.Title>Agents</Card.Title></Card.Header>
			<Card.Content class="grid gap-2">
				<p class="text-muted-foreground text-xs">Leave all unticked to let every agent use it.</p>
				<div class="grid gap-2 sm:grid-cols-3">
					{#each agents as a (a.id)}
						<label class="flex items-center gap-2 text-sm">
							<Checkbox checked={(form.agents ?? []).includes(a.id)} onCheckedChange={(v) => toggleAgent(a.id, v === true)} />
							{a.name}
						</label>
					{:else}
						<p class="text-muted-foreground text-sm">No agents yet.</p>
					{/each}
				</div>
			</Card.Content>
		</Card.Root>
		<div class="flex items-center gap-2">
			<Button type="submit" disabled={saving}>Save</Button>
			{#if dirty}<span class="text-muted-foreground text-xs">Unsaved changes</span>{/if}
			<Button type="button" variant="destructive" class="ml-auto" onclick={remove}>Delete</Button>
		</div>
	</form>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
