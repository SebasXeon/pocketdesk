<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { pb } from '#lib/pb.js';
	import { auth } from '#lib/auth.svelte.js';
	import { notifyPrefs, notifyReason, chime, desktopSupported, type ConvState } from '#lib/notify.svelte.js';
	import type { Conversation } from '#lib/types.js';

	// Watches conversations and notifies when one needs this agent: a new
	// customer message (mine or unassigned), an assignment to me, or an AI
	// handoff. Nothing fires for a conversation already on screen.
	const known = new Map<string, ConvState>();
	let unread = $state(0);

	function snapshot(c: Conversation): ConvState {
		return { assignee: c.assignee, last_inbound_at: c.last_inbound_at, needs_human: c.needs_human, ai_agent: c.ai_agent, ai_paused: c.ai_paused };
	}

	function onScreen(id: string) {
		return document.visibilityState === 'visible' && document.hasFocus() && page.url.pathname.endsWith('/' + id);
	}

	function notify(c: Conversation, reason: string) {
		if (onScreen(c.id)) return;
		if (notifyPrefs.sound) chime();
		if (document.visibilityState !== 'visible') unread++;
		if (notifyPrefs.desktop && desktopSupported() && Notification.permission === 'granted' && document.visibilityState !== 'visible') {
			const who = c.expand?.contact?.name || 'A customer';
			const n = new Notification(`${reason} · ${who}`, { body: c.last_message_preview || '', tag: c.id });
			n.onclick = () => {
				window.focus();
				goto(`/inbox/all/${c.id}`);
				n.close();
			};
		}
	}

	// Keyed on the id alone: the auth record is replaced on every token refresh.
	const userId = $derived(auth.user?.id ?? '');

	$effect(() => {
		const me = userId;
		if (!me) return;
		let unsubscribe: (() => void) | undefined;
		let stale = false;
		(async () => {
			try {
				const open = await pb.collection('conversations').getList<Conversation>(1, 500, {
					filter: 'status != "resolved"',
					fields: 'id,assignee,last_inbound_at,needs_human,ai_agent,ai_paused'
				});
				for (const c of open.items) known.set(c.id, snapshot(c));
				const u = await pb.collection('conversations').subscribe<Conversation>(
					'*',
					(e) => {
						if (e.action === 'delete') {
							known.delete(e.record.id);
							return;
						}
						const prev = known.get(e.record.id);
						const next = snapshot(e.record);
						known.set(e.record.id, next);
						const reason = notifyReason(prev, next, me, notifyPrefs);
						if (reason) notify(e.record, reason);
					},
					{ expand: 'contact' }
				);
				if (stale) u();
				else unsubscribe = u;
			} catch {
				// Realtime reconnects by itself; notifications are best effort.
			}
		})();
		return () => {
			stale = true;
			unsubscribe?.();
		};
	});

	$effect(() => {
		const clear = () => {
			if (document.visibilityState === 'visible') unread = 0;
		};
		document.addEventListener('visibilitychange', clear);
		return () => document.removeEventListener('visibilitychange', clear);
	});

	$effect(() => {
		document.title = (unread ? `(${unread}) ` : '') + document.title.replace(/^\(\d+\) /, '');
	});
</script>
