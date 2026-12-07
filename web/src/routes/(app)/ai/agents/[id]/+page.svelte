<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { pb, errorMessage, type User } from '#lib/pb.js';
	import { BUILTIN_TOOLS, CLAUDE_MODELS, KNOWLEDGE_MODES, type AIAgent, type AIProvider, type AITool } from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import { Checkbox } from '#lib/components/ui/checkbox/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	const id = $derived(page.params.id ?? '');
	let form = $state<AIAgent | null>(null);
	let providers = $state<AIProvider[]>([]);
	let tools = $state<AITool[]>([]);
	let users = $state<User[]>([]);

	$effect(() => {
		const aid = id;
		(async () => {
			try {
				const a = await pb.collection('ai_agents').getOne<AIAgent>(aid);
				if (!a.builtin_tools?.length) a.builtin_tools = BUILTIN_TOOLS.filter((t) => t.default).map((t) => t.name);
				form = a;
				[providers, tools, users] = await Promise.all([
					pb.collection('ai_providers').getFullList<AIProvider>({ sort: 'name' }),
					pb.collection('ai_tools').getFullList<AITool>({ sort: 'name' }),
					pb.collection('users').getFullList<User>({ sort: 'name' })
				]);
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	const provider = $derived(providers.find((p) => p.id === form?.provider));

	function toggle(list: string[] | null, name: string, on: boolean): string[] {
		const l = (list ?? []).filter((x) => x !== name);
		return on ? [...l, name] : l;
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!form) return;
		const f = $state.snapshot(form);
		try {
			await pb.collection('ai_agents').update(id, {
				name: f.name, enabled: f.enabled, provider: f.provider, model: f.model.trim(), effort: f.effort,
				instructions: f.instructions, guardrails: f.guardrails, builtin_tools: f.builtin_tools, tools: f.tools,
				mode: f.mode, max_steps: f.max_steps, max_replies_per_run: f.max_replies_per_run, max_ai_turns: f.max_ai_turns,
				handoff_assignee: f.handoff_assignee, knowledge: f.knowledge || 'tool', see_images: f.see_images
			});
			toast.success('Agent saved');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	async function remove() {
		if (!confirm('Delete this agent? Its run log is kept.')) return;
		try {
			await pb.collection('ai_agents').delete(id);
			goto('/ai/agents');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}

	const select = 'border-input bg-background h-8 rounded-lg border px-2 text-sm';
</script>

<svelte:head><title>{form?.name ?? 'Agent'} · PocketDesk</title></svelte:head>

{#if form}
	<form class="grid max-w-3xl gap-4 p-6" onsubmit={save}>
		<div class="flex items-center gap-3">
			<h1 class="text-xl font-semibold">{form.name}</h1>
			<div class="ml-auto flex items-center gap-2"><Switch id="en" bind:checked={form.enabled} /><Label for="en">Enabled</Label></div>
		</div>

		<Card.Root>
			<Card.Header><Card.Title>Model</Card.Title></Card.Header>
			<Card.Content class="grid gap-3 sm:grid-cols-2">
				<div class="grid gap-1 sm:col-span-2"><Label for="name">Name</Label><Input id="name" required bind:value={form.name} /></div>
				<div class="grid gap-1">
					<Label for="prov">Provider</Label>
					<select id="prov" class={select} bind:value={form.provider}>
						<option value="">Choose…</option>
						{#each providers as p (p.id)}<option value={p.id}>{p.name}</option>{/each}
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="model">Model</Label>
					<Input id="model" list="models" bind:value={form.model} placeholder={provider?.kind === 'openai_compat' ? 'gpt-…, llama3.1…' : 'claude-opus-5-5'} />
					<datalist id="models">{#each CLAUDE_MODELS as m (m)}<option value={m}></option>{/each}</datalist>
				</div>
				<div class="grid gap-1">
					<Label for="effort">Effort</Label>
					<select id="effort" class={select} bind:value={form.effort}>
						<option value="">Model default</option>
						<option value="low">Low: fastest, cheapest</option>
						<option value="medium">Medium</option>
						<option value="high">High</option>
						<option value="xhigh">Extra high</option>
						<option value="max">Max</option>
					</select>
				</div>
				<div class="grid gap-1">
					<Label for="mode">Mode</Label>
					<select id="mode" class={select} bind:value={form.mode}>
						<option value="draft">Draft: suggest replies for a human to send</option>
						<option value="auto_reply">Auto-reply: send replies on its own</option>
					</select>
				</div>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header>
				<Card.Title>Instructions</Card.Title>
				<Card.Description>Workspace instructions from General settings come first; these add to them.</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-3">
				<div class="grid gap-1">
					<Label for="ins">What this agent does and how</Label>
					<Textarea id="ins" rows={8} bind:value={form.instructions} placeholder="You answer questions about orders and shipping. Look up orders with lookup_order before answering…" />
				</div>
				<div class="grid gap-1">
					<Label for="gr">Guardrails</Label>
					<Textarea id="gr" rows={4} bind:value={form.guardrails} placeholder={'Never promise refunds.\nNever share another customer\'s data.\nHand off any complaint about a delivery driver.'} />
					<p class="text-muted-foreground text-xs">Rules that override everything else. Limits below are enforced in code, whatever the model says.</p>
				</div>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header><Card.Title>Knowledge base</Card.Title></Card.Header>
			<Card.Content class="grid gap-2">
				{#each KNOWLEDGE_MODES as m (m.value)}
					<label class="flex items-start gap-2 text-sm">
						<input type="radio" name="knowledge" class="mt-1" value={m.value} checked={(form.knowledge || 'tool') === m.value} onchange={() => form && (form.knowledge = m.value)} />
						<span><span class="font-medium">{m.label}</span><span class="text-muted-foreground block text-xs">{m.help}</span></span>
					</label>
				{/each}
				<p class="text-muted-foreground text-xs">Write what it should know under <a class="underline" href="/ai/knowledge">AI → Knowledge</a>. Items can be limited to some agents.</p>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header><Card.Title>Photos and voice notes</Card.Title></Card.Header>
			<Card.Content class="grid gap-2">
				<label class="flex items-start gap-2 text-sm">
					<input type="checkbox" class="mt-1" bind:checked={form.see_images} />
					<span>
						<span class="font-medium">See the customer's photos</span>
						<span class="text-muted-foreground block text-xs">
							Sends the customer's latest 3 photos to the model with the conversation. The model must accept images (Claude does; for
							OpenAI-compatible providers, pick a vision model).
						</span>
					</span>
				</label>
				<p class="text-muted-foreground text-xs">
					Voice notes are read from their transcript once transcription is set up in <a class="underline" href="/settings/general">Settings → General</a>.
				</p>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header><Card.Title>Tools</Card.Title></Card.Header>
			<Card.Content class="grid gap-4 sm:grid-cols-2">
				<div class="grid content-start gap-2">
					<p class="text-sm font-medium">Built-in</p>
					{#each BUILTIN_TOOLS as t (t.name)}
						<label class="flex items-center gap-2 text-sm">
							<Checkbox
								checked={t.name === 'handoff_to_human' || (form.builtin_tools ?? []).includes(t.name)}
								disabled={t.name === 'handoff_to_human'}
								onCheckedChange={(v) => form && (form.builtin_tools = toggle(form.builtin_tools, t.name, v === true))}
							/>
							{t.label}
						</label>
					{/each}
				</div>
				<div class="grid content-start gap-2">
					<p class="text-sm font-medium">HTTP tools</p>
					{#each tools as t (t.id)}
						<label class="flex items-center gap-2 text-sm">
							<Checkbox checked={form.tools.includes(t.id)} onCheckedChange={(v) => form && (form.tools = toggle(form.tools, t.id, v === true))} />
							<code class="text-xs">{t.name}</code>
							{#if t.requires_approval}<span class="text-muted-foreground text-xs">(needs approval)</span>{/if}
							{#if !t.enabled}<span class="text-muted-foreground text-xs">(disabled)</span>{/if}
						</label>
					{:else}
						<p class="text-muted-foreground text-sm">None yet. <a class="underline" href="/ai/tools">Add one</a>.</p>
					{/each}
				</div>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header><Card.Title>Limits and handoff</Card.Title></Card.Header>
			<Card.Content class="grid gap-3 sm:grid-cols-3">
				<div class="grid gap-1"><Label for="ms">Model calls per run</Label><Input id="ms" type="number" min="1" max="50" bind:value={form.max_steps} /></div>
				<div class="grid gap-1"><Label for="mr">Replies per run</Label><Input id="mr" type="number" min="1" max="10" bind:value={form.max_replies_per_run} /></div>
				<div class="grid gap-1"><Label for="mt">AI replies before handoff</Label><Input id="mt" type="number" min="1" max="100" bind:value={form.max_ai_turns} /></div>
				<div class="grid gap-1 sm:col-span-3">
					<Label for="ha">On handoff, assign to</Label>
					<select id="ha" class={select} bind:value={form.handoff_assignee}>
						<option value="">Nobody (stays unassigned, in Needs human)</option>
						{#each users as u (u.id)}<option value={u.id}>{u.name || u.email}</option>{/each}
					</select>
				</div>
			</Card.Content>
		</Card.Root>

		<div class="flex gap-2">
			<Button type="submit">Save</Button>
			<Button type="button" variant="destructive" class="ml-auto" onclick={remove}>Delete agent</Button>
		</div>
	</form>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
