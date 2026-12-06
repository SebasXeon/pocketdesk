import type { RecordModel } from 'pocketbase';
import type { User } from './pb';

export type Status = 'open' | 'pending' | 'resolved';

export interface Inbox extends RecordModel {
	name: string;
	enabled: boolean;
	phone_number_id: string;
	waba_id: string;
	api_version: string;
	display_phone: string;
	auth_error: boolean;
}

export interface Contact extends RecordModel {
	name: string;
	phone: string;
	email: string;
	notes: string;
	blocked: boolean;
}

export interface Identity extends RecordModel {
	contact: string;
	channel: 'whatsapp';
	identifier: string;
}

export interface Conversation extends RecordModel {
	contact: string;
	inbox: string;
	status: Status;
	assignee: string;
	ai_agent: string;
	ai_paused: boolean;
	needs_human: boolean;
	tags: string[] | null;
	last_inbound_at: string;
	last_message_at: string;
	last_message_preview: string;
	unread_count: number;
	resolved_at: string;
	expand?: { contact?: Contact; inbox?: Inbox; assignee?: User; ai_agent?: AIAgent };
}

export type Direction = 'in' | 'out' | 'note' | 'activity';
export type MessageStatus = 'received' | 'pending' | 'sent' | 'delivered' | 'read' | 'failed';

export interface Message extends RecordModel {
	conversation: string;
	direction: Direction;
	sender_type: 'contact' | 'user' | 'ai' | 'system';
	sender_user: string;
	sender_ai: string;
	kind: string;
	body: string;
	attachments: string[];
	wa_message_id: string;
	status: MessageStatus;
	error: string;
	meta: Record<string, unknown> | null;
	expand?: { sender_user?: User; sender_ai?: AIAgent };
}

export interface Template extends RecordModel {
	inbox: string;
	name: string;
	language: string;
	category: string;
	status: string;
	components: { type: string; format?: string; text?: string }[] | null;
}

export interface AIAgent extends RecordModel {
	name: string;
	enabled: boolean;
	mode: 'auto_reply' | 'draft';
}

export interface Settings extends RecordModel {
	ai_enabled: boolean;
	default_ai_agent: string;
	workspace_instructions: string;
}

export const SETTINGS_ID = 'pdsettings00001';
