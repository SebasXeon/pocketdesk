// Adapted from LibreDesk (https://github.com/abhinavxd/libredesk), AGPL-3.0.
// SPDX-License-Identifier: AGPL-3.0-or-later

package ingest

import (
	"fmt"

	"github.com/SebasXeon/pocketdesk/internal/store"
	"github.com/SebasXeon/pocketdesk/internal/whatsapp"
)

// statusRank orders delivery statuses. Updates only move forward, and
// failed is final.
var statusRank = map[string]int{"pending": 0, "sent": 1, "delivered": 2, "read": 3, "failed": 4}

// Status applies a delivery status to an outbound message of the inbox.
// A status for an unknown message is retried for a while (the send may not
// be stored yet), then dropped.
func (in *Ingester) Status(inboxID string, st whatsapp.ParsedStatus) error {
	if st.MessageID == "" {
		return nil
	}
	next, ok := statusRank[st.Status]
	if !ok {
		return nil
	}
	msg, err := store.MessageByWAID(in.App, inboxID, st.MessageID)
	if err != nil {
		return err
	}
	if msg == nil {
		if !st.Timestamp.IsZero() && in.Now().Sub(st.Timestamp) > statusNotFoundGrace {
			in.Log.Warn("dropping whatsapp status for unknown message", "wa_message_id", st.MessageID, "status", st.Status)
			return nil
		}
		return fmt.Errorf("message %s not found for status %s", st.MessageID, st.Status)
	}
	cur := msg.GetString("status")
	if cur == "failed" || statusRank[cur] >= next {
		return nil
	}
	msg.Set("status", st.Status)
	if st.Status == "failed" {
		reason := st.UserMsg
		if reason == "" {
			reason = "WhatsApp could not deliver the message"
		}
		if st.ErrorCode != 0 {
			reason = fmt.Sprintf("%s (code %d)", reason, st.ErrorCode)
		}
		msg.Set("error", reason)
	}
	meta := map[string]any{}
	_ = msg.UnmarshalJSONField("meta", &meta)
	meta["provider_"+st.Status+"_at"] = st.Timestamp
	msg.Set("meta", meta)
	return in.App.Save(msg)
}
