// Notifications for the agent: a sound and a browser notification when a
// conversation needs them. Preferences live in this browser only.
import type { Conversation } from './types.js';

const KEY = 'pd.notifications';

export interface NotifyPrefs {
	sound: boolean;
	desktop: boolean;
	/** Also notify about unassigned conversations, not only mine. */
	unassigned: boolean;
}

function load(): NotifyPrefs {
	const base: NotifyPrefs = { sound: true, desktop: false, unassigned: true };
	try {
		return { ...base, ...JSON.parse(localStorage.getItem(KEY) ?? '{}') };
	} catch {
		return base;
	}
}

export const notifyPrefs = $state<NotifyPrefs>(typeof localStorage === 'undefined' ? { sound: true, desktop: false, unassigned: true } : load());

export function saveNotifyPrefs() {
	localStorage.setItem(KEY, JSON.stringify(notifyPrefs));
}

/** The part of a conversation the watcher compares. */
export type ConvState = Pick<Conversation, 'assignee' | 'last_inbound_at' | 'needs_human' | 'ai_agent' | 'ai_paused'>;

/**
 * notifyReason says why a change to a conversation should notify me, or
 * returns null. prev is undefined for a conversation not seen before.
 */
export function notifyReason(prev: ConvState | undefined, next: ConvState, me: string, prefs: NotifyPrefs): string | null {
	const mine = next.assignee === me;
	const relevant = mine || (prefs.unassigned && !next.assignee);
	if (next.needs_human && !prev?.needs_human && relevant) return 'Needs a human';
	if (mine && prev && prev.assignee !== me) return 'Assigned to you';
	const newInbound = next.last_inbound_at && next.last_inbound_at !== (prev?.last_inbound_at ?? '');
	// An AI agent answering on its own does not need a person.
	const aiHandling = !!next.ai_agent && !next.ai_paused && !next.needs_human;
	if (newInbound && relevant && !aiHandling) return 'New message';
	return null;
}

let audio: AudioContext | undefined;

/** chime plays a short two-note sound, with no audio file to load. */
export function chime() {
	try {
		audio ??= new AudioContext();
		const now = audio.currentTime;
		for (const [i, freq] of [880, 1320].entries()) {
			const osc = audio.createOscillator();
			const gain = audio.createGain();
			osc.type = 'sine';
			osc.frequency.value = freq;
			const t = now + i * 0.12;
			gain.gain.setValueAtTime(0.0001, t);
			gain.gain.exponentialRampToValueAtTime(0.15, t + 0.02);
			gain.gain.exponentialRampToValueAtTime(0.0001, t + 0.25);
			osc.connect(gain).connect(audio.destination);
			osc.start(t);
			osc.stop(t + 0.3);
		}
	} catch {
		// Audio is unavailable until the user interacts with the page.
	}
}

export function desktopSupported() {
	return typeof Notification !== 'undefined';
}
