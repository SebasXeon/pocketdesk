// SPDX-License-Identifier: AGPL-3.0-or-later

package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/pocketbase/pocketbase/core"

	"github.com/SebasXeon/pocketdesk/internal/llm"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
)

// maxToolResponse caps what an HTTP tool hands back to the model.
const maxToolResponse = 16 << 10

// ErrBlockedAddress is returned when an HTTP tool targets a private address.
var ErrBlockedAddress = errors.New("the address is private or local; HTTP tools may only call public hosts")

// GuardedClient returns an HTTP client that refuses to connect to
// loopback, private, link-local and other non-public addresses, checked
// at dial time so DNS answers and redirects cannot get around it.
func GuardedClient(allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	if !allowPrivate {
		dialer.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !PublicAddr(ip) {
				return ErrBlockedAddress
			}
			return nil
		}
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = dialer.DialContext
	tr.Proxy = nil // a proxy would hide the real destination from the guard
	return &http.Client{
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// PublicAddr reports whether ip is a routable public address.
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() &&
		!ip.IsLinkLocalMulticast() && !ip.IsMulticast() && !ip.IsUnspecified() &&
		!ip.IsInterfaceLocalMulticast() && !cgnat.Contains(ip)
}

// httpTool calls an admin-defined endpoint with the model's arguments.
type httpTool struct {
	rec    *core.Record
	client *http.Client
}

func (t *httpTool) Def() llm.ToolDef {
	schema := json.RawMessage(t.rec.GetString("params_schema"))
	if len(schema) == 0 || string(schema) == "null" {
		schema = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return llm.ToolDef{Name: t.rec.GetString("name"), Description: t.rec.GetString("description"), Schema: schema}
}

func (t *httpTool) NeedsApproval() bool { return t.rec.GetBool("requires_approval") }

func (t *httpTool) Execute(ctx context.Context, rc *RunCtx, input json.RawMessage) (Result, error) {
	timeout := time.Duration(t.rec.GetInt("timeout_ms")) * time.Millisecond
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	method := t.rec.GetString("method")
	u, err := url.Parse(t.rec.GetString("url"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return Result{}, toolErr("the tool's URL is invalid")
	}
	var body io.Reader
	if method == http.MethodGet || method == http.MethodDelete {
		var args map[string]any
		_ = json.Unmarshal(input, &args)
		q := u.Query()
		for k, v := range args {
			switch x := v.(type) {
			case string:
				q.Set(k, x)
			default:
				b, _ := json.Marshal(x)
				q.Set(k, string(b))
			}
		}
		u.RawQuery = q.Encode()
	} else {
		body = bytes.NewReader(input)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return Result{}, toolErr("%v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json, text/plain;q=0.9, */*;q=0.5")
	req.Header.Set("User-Agent", "PocketDesk-AI-Tool/1")
	raw, err := secrets.Get(rc.R.Cipher, t.rec, "headers")
	if err != nil {
		return Result{}, toolErr("the tool's headers cannot be read")
	}
	if strings.TrimSpace(raw) != "" {
		var hs map[string]string
		if err := json.Unmarshal([]byte(raw), &hs); err != nil {
			return Result{}, toolErr("the tool's headers are not a JSON object of strings")
		}
		for k, v := range hs {
			req.Header.Set(k, v)
		}
	}

	resp, err := t.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrBlockedAddress) {
			return Result{}, toolErr("%v", ErrBlockedAddress)
		}
		return Result{}, toolErr("request failed: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, maxToolResponse+1))
	out := string(data)
	if len(data) > maxToolResponse {
		out = string(data[:maxToolResponse]) + "\n[truncated]"
	}
	if resp.StatusCode >= 400 {
		return Result{}, toolErr("HTTP %d: %s", resp.StatusCode, out)
	}
	return Result{Output: fmt.Sprintf("HTTP %d\n%s", resp.StatusCode, out)}, nil
}
