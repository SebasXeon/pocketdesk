// SPDX-License-Identifier: AGPL-3.0-or-later

// Command simulate-webhook signs synthetic WhatsApp Cloud API webhooks and
// posts them to a local PocketDesk, so the inbox can be tried without Meta.
// Use fake numbers only.
//
//	go run ./scripts/simulate-webhook -inbox INBOX_ID -secret APP_SECRET -pnid PHONE_NUMBER_ID
//	go run ./scripts/simulate-webhook -inbox INBOX_ID -secret APP_SECRET -pnid PHONE_NUMBER_ID -scenario demo
//
// Scenarios:
//
//	text           one text message from -phone (and -bsuid when set)
//	bsuid          one text message from -bsuid only, with no phone number
//	number-change  a user_changed_number event from -phone to -new-phone
//	status         a status update (-status) for the outgoing message -wamid
//	demo           bsuid, then the same user with -phone, then number-change:
//	               PocketDesk should end with one contact holding the new
//	               phone and the BSUID, and one conversation
package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

type sim struct {
	url, inbox, secret, pnid, name string
}

func main() {
	s := sim{}
	flag.StringVar(&s.url, "url", "http://127.0.0.1:8090", "PocketDesk base URL")
	flag.StringVar(&s.inbox, "inbox", "", "inbox record id (required)")
	flag.StringVar(&s.secret, "secret", os.Getenv("PD_SIM_APP_SECRET"), "the inbox's app secret (or PD_SIM_APP_SECRET)")
	flag.StringVar(&s.pnid, "pnid", "", "the inbox's phone number ID (required)")
	flag.StringVar(&s.name, "name", "Test Customer", "customer profile name")
	scenario := flag.String("scenario", "text", "text, bsuid, number-change, status or demo")
	phone := flag.String("phone", "15550001111", "customer phone (wa_id), digits only")
	bsuid := flag.String("bsuid", "", "customer business-scoped user ID, such as US.SIM0000000001")
	newPhone := flag.String("new-phone", "15550002222", "new phone for number-change")
	text := flag.String("text", "Hello! This is a simulated message.", "message text")
	wamid := flag.String("wamid", "", "outgoing message id for status")
	status := flag.String("status", "delivered", "sent, delivered, read or failed")
	flag.Parse()

	if s.inbox == "" || s.pnid == "" || s.secret == "" {
		fmt.Fprintln(os.Stderr, "-inbox, -pnid and -secret are required")
		flag.Usage()
		os.Exit(2)
	}
	demoBSUID := *bsuid
	if demoBSUID == "" {
		demoBSUID = "US.SIM0000000001"
	}

	var err error
	switch *scenario {
	case "text":
		err = s.post(s.message(*phone, *bsuid, *text))
	case "bsuid":
		err = s.post(s.message("", demoBSUID, *text))
	case "number-change":
		err = s.post(s.numberChange(*phone, *bsuid, *newPhone))
	case "status":
		if *wamid == "" {
			err = fmt.Errorf("-wamid is required for status")
			break
		}
		err = s.post(s.status(*wamid, *status, *phone))
	case "demo":
		steps := []struct {
			label string
			body  map[string]any
		}{
			{"message from a BSUID only", s.message("", demoBSUID, "Hi, I can't share my number yet.")},
			{"same user, now with a phone", s.message(*phone, demoBSUID, "Here is my number now.")},
			{"user changed number", s.numberChange(*phone, demoBSUID, *newPhone)},
			{"message from the new number", s.message(*newPhone, demoBSUID, "Writing from my new number.")},
		}
		for _, st := range steps {
			fmt.Println("→", st.label)
			if err = s.post(st.body); err != nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
	default:
		err = fmt.Errorf("unknown scenario %q", *scenario)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

var seq int

func id(prefix string) string {
	seq++
	return fmt.Sprintf("wamid.SIM.%s.%d.%d", prefix, time.Now().UnixNano(), seq)
}

func now() string { return strconv.FormatInt(time.Now().Unix(), 10) }

func (s sim) wrap(value map[string]any) map[string]any {
	value["messaging_product"] = "whatsapp"
	value["metadata"] = map[string]any{"display_phone_number": "15550000000", "phone_number_id": s.pnid}
	return map[string]any{"object": "whatsapp_business_account", "entry": []any{map[string]any{
		"id": "WABA_SIM", "changes": []any{map[string]any{"field": "messages", "value": value}},
	}}}
}

func (s sim) message(phone, bsuid, text string) map[string]any {
	contact := map[string]any{"profile": map[string]any{"name": s.name}}
	msg := map[string]any{"id": id("in"), "timestamp": now(), "type": "text", "text": map[string]any{"body": text}}
	if phone != "" {
		contact["wa_id"] = phone
		msg["from"] = phone
	}
	if bsuid != "" {
		contact["user_id"] = bsuid
		msg["from_user_id"] = bsuid
	}
	return s.wrap(map[string]any{"contacts": []any{contact}, "messages": []any{msg}})
}

func (s sim) numberChange(oldPhone, bsuid, newPhone string) map[string]any {
	msg := map[string]any{"from": oldPhone, "id": id("sys"), "timestamp": now(), "type": "system",
		"system": map[string]any{"type": "user_changed_number", "body": "User changed number", "new_wa_id": newPhone}}
	if bsuid != "" {
		msg["from_user_id"] = bsuid
	}
	return s.wrap(map[string]any{"messages": []any{msg}})
}

func (s sim) status(wamid, status, phone string) map[string]any {
	return s.wrap(map[string]any{"statuses": []any{map[string]any{
		"id": wamid, "status": status, "timestamp": now(), "recipient_id": phone,
	}}})
}

func (s sim) post(payload map[string]any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, []byte(s.secret))
	mac.Write(body)
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(s.url, "/")+"/webhooks/whatsapp/"+s.inbox, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	fmt.Printf("  HTTP %d %s\n", resp.StatusCode, strings.TrimSpace(string(out)))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("webhook answered %d", resp.StatusCode)
	}
	return nil
}
