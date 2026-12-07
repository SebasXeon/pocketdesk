<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { toggleMode } from 'mode-watcher';
	import Inbox from '@lucide/svelte/icons/inbox';
	import Users from '@lucide/svelte/icons/users';
	import Bot from '@lucide/svelte/icons/bot';
	import Workflow from '@lucide/svelte/icons/workflow';
	import Settings from '@lucide/svelte/icons/settings';
	import SunMoon from '@lucide/svelte/icons/sun-moon';
	import LogOut from '@lucide/svelte/icons/log-out';
	import UserIcon from '@lucide/svelte/icons/user';
	import { auth } from '#lib/auth.svelte.js';
	import { pd } from '#lib/pb.js';
	import { initials } from '#lib/format.js';
	import NotificationWatcher from '#lib/components/NotificationWatcher.svelte';
	import * as Avatar from '#lib/components/ui/avatar/index.js';
	import * as DropdownMenu from '#lib/components/ui/dropdown-menu/index.js';
	import * as Tooltip from '#lib/components/ui/tooltip/index.js';
	import { cn } from '#lib/utils.js';

	let { children } = $props();

	// AGPL §13: every user of this server can get its source.
	let sourceURL = $state('https://github.com/SebasXeon/pocketdesk');

	onMount(() => {
		auth.refresh();
		pd<{ source_url: string }>('/config')
			.then((c) => c.source_url && (sourceURL = c.source_url))
			.catch(() => {});
	});

	$effect(() => {
		if (!auth.user) goto('/login');
	});

	const nav = $derived(
		[
			{ href: '/inbox/mine', match: '/inbox', label: 'Inbox', icon: Inbox },
			{ href: '/contacts', match: '/contacts', label: 'Contacts', icon: Users },
			{ href: '/ai/agents', match: '/ai', label: 'AI', icon: Bot, admin: true },
			{ href: '/automations', match: '/automations', label: 'Automations', icon: Workflow, admin: true },
			{ href: auth.isAdmin ? '/settings/inboxes' : '/settings/replies', match: '/settings', label: 'Settings', icon: Settings }
		].filter((n) => !n.admin || auth.isAdmin)
	);

	function logout() {
		auth.logout();
		goto('/login');
	}
</script>

<Tooltip.Provider delayDuration={200}>
	<div class="flex h-full">
		<nav class="bg-sidebar flex w-14 shrink-0 flex-col items-center gap-1 border-r py-3">
			<a href="/inbox/mine" class="text-primary mb-3 text-lg font-bold" aria-label="PocketDesk home"
				>PD</a
			>
			{#each nav as item (item.href)}
				<Tooltip.Root>
					<Tooltip.Trigger>
						{#snippet child({ props })}
							<a
								{...props}
								href={item.href}
								aria-label={item.label}
								class={cn(
									'text-muted-foreground hover:bg-accent hover:text-foreground flex size-9 items-center justify-center rounded-md',
									page.url.pathname.startsWith(item.match) && 'bg-accent text-foreground'
								)}
							>
								<item.icon class="size-5" />
							</a>
						{/snippet}
					</Tooltip.Trigger>
					<Tooltip.Content side="right">{item.label}</Tooltip.Content>
				</Tooltip.Root>
			{/each}

			<div class="mt-auto flex flex-col items-center gap-2">
				<DropdownMenu.Root>
					<DropdownMenu.Trigger aria-label="Account menu">
						<Avatar.Root class="size-8">
							<Avatar.Fallback class="text-xs">{initials(auth.user?.name || auth.user?.email || '')}</Avatar.Fallback>
						</Avatar.Root>
					</DropdownMenu.Trigger>
					<DropdownMenu.Content side="right" align="end" class="w-56">
						<DropdownMenu.Label class="font-normal">
							<div class="font-medium">{auth.user?.name || 'Signed in'}</div>
							<div class="text-muted-foreground text-xs">{auth.user?.email}</div>
						</DropdownMenu.Label>
						<DropdownMenu.Separator />
						<DropdownMenu.Item onSelect={() => goto('/account')}><UserIcon /> Account</DropdownMenu.Item>
						<DropdownMenu.Item onSelect={toggleMode}><SunMoon /> Toggle theme</DropdownMenu.Item>
						<DropdownMenu.Separator />
						<DropdownMenu.Item onSelect={() => window.open(sourceURL, '_blank', 'noopener')}>
							Source code (AGPL-3.0)
						</DropdownMenu.Item>
						<DropdownMenu.Item onSelect={logout}><LogOut /> Sign out</DropdownMenu.Item>
					</DropdownMenu.Content>
				</DropdownMenu.Root>
			</div>
		</nav>
		<div class="flex min-w-0 flex-1 flex-col">
			<div class="min-h-0 flex-1">
				{@render children()}
				<NotificationWatcher />
			</div>
			<footer class="text-muted-foreground border-t px-3 py-1 text-[11px]">
				PocketDesk is free software under the
				<a class="underline" href="https://www.gnu.org/licenses/agpl-3.0.html" target="_blank" rel="noopener"
					>AGPL-3.0</a
				>, derived from LibreDesk.
				<a class="underline" href={sourceURL} target="_blank" rel="noopener">Get the source</a>.
			</footer>
		</div>
	</div>
</Tooltip.Provider>
