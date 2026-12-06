<script lang="ts">
	import { toast } from 'svelte-sonner';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import Plus from '@lucide/svelte/icons/plus';
	import X from '@lucide/svelte/icons/x';
	import { pb, errorMessage, type User } from '#lib/pb.js';
	import {
		TRIGGERS, RULE_FIELDS, OPS_BY_KIND, RULE_ACTIONS, MESSAGE_KINDS,
		type AutomationRule, type AIAgent, type Inbox, type RuleCondition, type RuleConditions, type RuleAction, type FieldKind
	} from '#lib/types.js';
	import { Button } from '#lib/components/ui/button/index.js';
	import { Input } from '#lib/components/ui/input/index.js';
	import { Label } from '#lib/components/ui/label/index.js';
	import { Switch } from '#lib/components/ui/switch/index.js';
	import { Textarea } from '#lib/components/ui/textarea/index.js';
	import * as Card from '#lib/components/ui/card/index.js';

	const id = $derived(page.params.id ?? '');
	let rule = $state<AutomationRule | null>(null);
	let conds = $state<RuleConditions>({ logic: 'all', groups: [] });
	let actions = $state<RuleAction[]>([]);
	let users = $state<User[]>([]);
	let agents = $state<AIAgent[]>([]);
	let inboxes = $state<Inbox[]>([]);
	let saving = $state(false);

	const select = 'border-input bg-background h-8 rounded-lg border px-2 text-sm';
	const statuses = ['open', 'pending', 'resolved'];

	$effect(() => {
		const rid = id;
		(async () => {
			try {
				const r = await pb.collection('automation_rules').getOne<AutomationRule>(rid);
				rule = r;
				conds = { logic: r.conditions?.logic || 'all', groups: (r.conditions?.groups ?? []).map((g) => ({ logic: g.logic || 'all', rules: g.rules ?? [] })) };
				actions = r.actions ?? [];
			} catch (err) {
				toast.error(errorMessage(err));
			}
		})();
	});

	$effect(() => {
		pb.collection('users').getFullList<User>({ sort: 'name' }).then((u) => (users = u)).catch(() => {});
		pb.collection('ai_agents').getFullList<AIAgent>({ sort: 'name' }).then((a) => (agents = a)).catch(() => {});
		pb.collection('inboxes').getFullList<Inbox>({ sort: 'name' }).then((i) => (inboxes = i)).catch(() => {});
	});

	const needsMinutes = $derived(TRIGGERS.find((t) => t.value === rule?.trigger)?.minutes ?? false);

	function kindOf(field: string): FieldKind {
		return RULE_FIELDS.find((f) => f.value === field)?.kind ?? 'text';
	}
	function hasValue(c: RuleCondition) {
		const k = kindOf(c.field);
		return k !== 'bool' && c.op !== 'set' && c.op !== 'not_set';
	}
	function setField(c: RuleCondition, field: string) {
		c.field = field;
		const k = kindOf(field);
		c.op = OPS_BY_KIND[k][0].value;
		c.value = k === 'status' ? 'open' : k === 'kind' ? 'text' : k === 'user' ? (users[0]?.id ?? '') : k === 'inbox' ? (inboxes[0]?.id ?? '') : '';
	}
	function newCondition(): RuleCondition {
		return { field: 'message.text', op: 'contains', value: '' };
	}
	function actionKind(type: string) {
		return RULE_ACTIONS.find((a) => a.value === type)?.kind ?? 'none';
	}
	function setActionType(a: RuleAction, type: string) {
		a.type = type;
		a.value = actionKind(type) === 'status' ? 'open' : '';
	}

	async function save(e: SubmitEvent) {
		e.preventDefault();
		if (!rule) return;
		saving = true;
		const r = $state.snapshot(rule);
		try {
			rule = await pb.collection('automation_rules').update<AutomationRule>(id, {
				name: r.name,
				description: r.description,
				enabled: r.enabled,
				trigger: r.trigger,
				trigger_minutes: needsMinutes ? r.trigger_minutes : 0,
				mode: r.mode || 'all',
				position: r.position,
				conditions: $state.snapshot(conds),
				actions: $state.snapshot(actions)
			});
			toast.success('Rule saved');
		} catch (err) {
			toast.error(errorMessage(err));
		} finally {
			saving = false;
		}
	}

	async function remove() {
		if (!confirm('Delete this rule and its run log?')) return;
		try {
			await pb.collection('automation_rules').delete(id);
			goto('/automations');
		} catch (err) {
			toast.error(errorMessage(err));
		}
	}
</script>

<svelte:head><title>{rule?.name ?? 'Rule'} · PocketDesk</title></svelte:head>

{#snippet valueInput(c: RuleCondition)}
	{@const k = kindOf(c.field)}
	{#if k === 'status'}
		<select class={select} bind:value={c.value} aria-label="Value">{#each statuses as s (s)}<option>{s}</option>{/each}</select>
	{:else if k === 'kind'}
		<select class={select} bind:value={c.value} aria-label="Value">{#each MESSAGE_KINDS as s (s)}<option>{s}</option>{/each}</select>
	{:else if k === 'user'}
		<select class={select} bind:value={c.value} aria-label="Value">{#each users as u (u.id)}<option value={u.id}>{u.name || u.email}</option>{/each}</select>
	{:else if k === 'inbox'}
		<select class={select} bind:value={c.value} aria-label="Value">{#each inboxes as i (i.id)}<option value={i.id}>{i.name}</option>{/each}</select>
	{:else}
		<Input class="h-8 min-w-0 flex-1" type={k === 'number' ? 'number' : 'text'} bind:value={c.value} aria-label="Value" />
	{/if}
{/snippet}

{#if rule}
	<form class="grid max-w-3xl gap-4 p-6" onsubmit={save}>
		<div class="flex items-center gap-3">
			<Input class="max-w-sm text-lg font-semibold" bind:value={rule.name} required aria-label="Rule name" />
			<div class="ml-auto flex items-center gap-2"><Switch id="en" bind:checked={rule.enabled} /><Label for="en">Enabled</Label></div>
		</div>
		<Textarea rows={2} placeholder="What this rule is for (optional)" bind:value={rule.description} aria-label="Description" />

		<Card.Root>
			<Card.Header><Card.Title>When</Card.Title></Card.Header>
			<Card.Content class="grid gap-3">
				<select class={select} bind:value={rule.trigger} aria-label="Trigger">
					{#each TRIGGERS as t (t.value)}<option value={t.value}>{t.label}</option>{/each}
				</select>
				{#if needsMinutes}
					<div class="flex items-center gap-2 text-sm">
						<Label for="min">Minutes</Label>
						<Input id="min" class="h-8 w-28" type="number" min="1" required bind:value={rule.trigger_minutes} />
						<span class="text-muted-foreground text-xs">Fires once per conversation until someone writes again. Resolved conversations are skipped.</span>
					</div>
				{/if}
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header>
				<Card.Title>If</Card.Title>
				<Card.Description>No conditions means the rule always runs.</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-3">
				{#if conds.groups.length > 1}
					<div class="flex items-center gap-2 text-sm">
						Match
						<select class={select} bind:value={conds.logic} aria-label="Group logic">
							<option value="all">all groups</option><option value="any">any group</option>
						</select>
					</div>
				{/if}
				{#each conds.groups as g, gi (gi)}
					<div class="grid gap-2 rounded-lg border p-3">
						<div class="flex items-center gap-2 text-sm">
							<span class="font-medium">Group {gi + 1}:</span> match
							<select class={select} bind:value={g.logic} aria-label="Condition logic">
								<option value="all">all of</option><option value="any">any of</option>
							</select>
							<Button type="button" variant="ghost" size="icon-sm" class="ml-auto" aria-label="Remove group" onclick={() => conds.groups.splice(gi, 1)}><X /></Button>
						</div>
						{#each g.rules as c, ci (ci)}
							<div class="flex flex-wrap items-center gap-2">
								<select class={select} value={c.field} onchange={(e) => setField(c, e.currentTarget.value)} aria-label="Field">
									{#each RULE_FIELDS as f (f.value)}<option value={f.value}>{f.label}</option>{/each}
								</select>
								<select class={select} bind:value={c.op} aria-label="Operator">
									{#each OPS_BY_KIND[kindOf(c.field)] as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
									{#if !OPS_BY_KIND[kindOf(c.field)].some((o) => o.value === c.op)}<option value={c.op}>{c.op}</option>{/if}
								</select>
								{#if hasValue(c)}{@render valueInput(c)}{/if}
								<Button type="button" variant="ghost" size="icon-sm" aria-label="Remove condition" onclick={() => g.rules.splice(ci, 1)}><X /></Button>
							</div>
						{/each}
						<Button type="button" variant="outline" size="sm" class="justify-self-start" onclick={() => g.rules.push(newCondition())}><Plus /> Condition</Button>
					</div>
				{/each}
				<Button type="button" variant="outline" size="sm" class="justify-self-start" onclick={() => conds.groups.push({ logic: 'all', rules: [newCondition()] })}>
					<Plus /> Condition group
				</Button>
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Header>
				<Card.Title>Then</Card.Title>
				<Card.Description>Actions run in order; one failing does not stop the rest. Replies and notes can use {'{{contact.name}}'}.</Card.Description>
			</Card.Header>
			<Card.Content class="grid gap-3">
				{#each actions as a, ai (ai)}
					{@const k = actionKind(a.type)}
					<div class="flex flex-wrap items-start gap-2">
						<select class={select} value={a.type} onchange={(e) => setActionType(a, e.currentTarget.value)} aria-label="Action">
							{#each RULE_ACTIONS as t (t.value)}<option value={t.value}>{t.label}</option>{/each}
						</select>
						{#if k === 'agent'}
							<select class={select} bind:value={a.value} aria-label="Agent">
								<option value="">Default agent (General settings)</option>
								{#each agents as ag (ag.id)}<option value={ag.id}>{ag.name}{ag.enabled ? '' : ' (disabled)'}</option>{/each}
							</select>
						{:else if k === 'user'}
							<select class={select} bind:value={a.value} aria-label="User">
								<option value="">Nobody (unassign)</option>
								{#each users as u (u.id)}<option value={u.id}>{u.name || u.email}</option>{/each}
							</select>
						{:else if k === 'status'}
							<select class={select} bind:value={a.value} aria-label="Status">{#each statuses as s (s)}<option>{s}</option>{/each}</select>
						{:else if k === 'tags'}
							<Input class="h-8 min-w-0 flex-1" placeholder="tag, another-tag" bind:value={a.value} required aria-label="Tags" />
						{:else if k === 'text'}
							<Textarea class="min-w-0 flex-1" rows={2} bind:value={a.value} required aria-label="Text" />
						{/if}
						<Button type="button" variant="ghost" size="icon-sm" class="ml-auto" aria-label="Remove action" onclick={() => actions.splice(ai, 1)}><X /></Button>
					</div>
				{/each}
				<Button type="button" variant="outline" size="sm" class="justify-self-start" onclick={() => actions.push({ type: 'add_tags', value: '' })}><Plus /> Action</Button>
				{#if actions.some((a) => a.type === 'send_reply')}
					<p class="text-muted-foreground text-xs">Free-form replies only reach customers who wrote in the last 24 hours.</p>
				{/if}
			</Card.Content>
		</Card.Root>

		<Card.Root>
			<Card.Content class="flex flex-wrap items-center gap-4 pt-6 text-sm">
				<div class="flex items-center gap-2"><Label for="pos">Order</Label><Input id="pos" class="h-8 w-24" type="number" bind:value={rule.position} /></div>
				<div class="flex items-center gap-2">
					<Switch id="fm" checked={rule.mode === 'first_match'} onCheckedChange={(v) => rule && (rule.mode = v ? 'first_match' : 'all')} />
					<Label for="fm">Stop later rules when this one matches</Label>
				</div>
			</Card.Content>
		</Card.Root>

		<div class="flex gap-2">
			<Button type="submit" disabled={saving}>Save</Button>
			<a class="text-link self-center text-sm underline" href="/automations/runs?rule={rule.id}">Run log</a>
			<Button type="button" variant="destructive" class="ml-auto" onclick={remove}>Delete rule</Button>
		</div>
	</form>
{:else}
	<p class="text-muted-foreground p-6 text-sm">Loading…</p>
{/if}
