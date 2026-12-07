// SPDX-License-Identifier: AGPL-3.0-or-later

package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/apis"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tests"
	"github.com/pocketbase/pocketbase/tools/hook"

	"github.com/SebasXeon/pocketdesk/internal/api"
	"github.com/SebasXeon/pocketdesk/internal/app"
	"github.com/SebasXeon/pocketdesk/internal/config"
	"github.com/SebasXeon/pocketdesk/internal/crypto"
	"github.com/SebasXeon/pocketdesk/internal/events"
	"github.com/SebasXeon/pocketdesk/internal/secrets"
	"github.com/SebasXeon/pocketdesk/internal/testutil"
)

const (
	inboxID    = "inboxtest000001"
	openConv   = "convopen0000001"
	closedConv = "convclosed00001"
	adminID    = "useradmin000001"
	agentID    = "useragent000001"
)

// factory builds a served app with PocketDesk's features wired against a
// fake Graph API, plus an admin, an agent and two conversations: one whose
// 24h window is open and one whose window has closed.
func factory(publicURL string) func(t testing.TB) *tests.TestApp {
	return func(t testing.TB) *tests.TestApp {
		meta := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.HasSuffix(r.URL.Path, "/phone_numbers") {
				io.WriteString(w, `{"data":[{"id":"PN1"}]}`)
				return
			}
			io.WriteString(w, `{"id":"PN1","success":true}`)
		}))
		t.Cleanup(meta.Close)

		a := testutil.NewApp(t)
		c, _ := crypto.New(testutil.EncryptionKey)
		inbox := testutil.MustSave(t, a, "inboxes", map[string]any{"id": inboxID, "name": "T", "enabled": true, "phone_number_id": "PN1", "waba_id": "WABA1"})
		secrets.Set(c, inbox, "access_token", "tok")
		secrets.Set(c, inbox, "verify_token", "vt")
		if err := a.Save(inbox); err != nil {
			t.Fatal(err)
		}
		for id, role := range map[string]string{adminID: "admin", agentID: "agent"} {
			testutil.MustSave(t, a, "users", map[string]any{"id": id, "email": role + "@example.test", "name": role, "role": role, "password": "password123", "passwordConfirm": "password123"})
		}
		contact := testutil.MustSave(t, a, "contacts", map[string]any{"name": "Jane"})
		testutil.MustSave(t, a, "contact_identities", map[string]any{"contact": contact.Id, "channel": "whatsapp", "identifier": "15550001111"})
		testutil.MustSave(t, a, "conversations", map[string]any{"id": openConv, "contact": contact.Id, "inbox": inboxID, "status": "open", "last_inbound_at": time.Now().Add(-time.Hour)})
		// The window belongs to the contact and inbox, so the closed one needs
		// its own contact.
		other := testutil.MustSave(t, a, "contacts", map[string]any{"name": "Joe"})
		testutil.MustSave(t, a, "contact_identities", map[string]any{"contact": other.Id, "channel": "whatsapp", "identifier": "15550002222"})
		testutil.MustSave(t, a, "conversations", map[string]any{"id": closedConv, "contact": other.Id, "inbox": inboxID, "status": "resolved", "last_inbound_at": time.Now().Add(-48 * time.Hour)})

		svc, err := app.NewServices(a, config.Config{EncryptionKey: testutil.EncryptionKey, Workers: 1, WhatsAppBaseURL: meta.URL, PublicURL: publicURL})
		if err != nil {
			t.Fatal(err)
		}
		a.OnServe().BindFunc(func(e *core.ServeEvent) error {
			if err := app.Setup(svc, e); err != nil {
				return err
			}
			return e.Next()
		})
		return a
	}
}

func token(t testing.TB, a core.App, id string) string {
	u, err := a.FindRecordById("users", id)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := u.NewAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func count(t testing.TB, a core.App, col string, exp dbx.Expression) int {
	n, err := a.CountRecords(col, exp)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// run executes s with an auth token for user (empty: anonymous).
func run(t *testing.T, user string, s tests.ApiScenario) {
	t.Helper()
	if s.TestAppFactory == nil {
		s.TestAppFactory = factory("")
	}
	// The users are created by the factory, so their token is only known
	// once the app exists: set it ahead of PocketBase's auth middleware.
	if user != "" {
		s.BeforeTestFunc = func(tb testing.TB, a *tests.TestApp, e *core.ServeEvent) {
			tok := token(tb, a, user)
			e.Router.Bind(&hook.Handler[*core.RequestEvent]{
				Priority: apis.DefaultLoadAuthTokenMiddlewarePriority - 1,
				Func: func(re *core.RequestEvent) error {
					re.Request.Header.Set("Authorization", tok)
					return re.Next()
				},
			})
		}
	}
	s.Test(t)
}

func TestConversationRoutes(t *testing.T) {
	run(t, "", tests.ApiScenario{
		Name: "anonymous send is refused", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/messages",
		Body: strings.NewReader(`{"body":"hi"}`), ExpectedStatus: 401, ExpectedContent: []string{`"status":401`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "agent reply is queued and pauses the AI", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/messages",
		Body: strings.NewReader(`{"body":"Hello there"}`), ExpectedStatus: 200,
		ExpectedContent: []string{`"body":"Hello there"`, `"status":"pending"`, `"direction":"out"`},
		AfterTestFunc: func(t testing.TB, a *tests.TestApp, _ *http.Response) {
			if count(t, a, "jobs", dbx.HashExp{"kind": "outbound_send"}) != 1 {
				t.Fatal("the send must be queued")
			}
			c, _ := a.FindRecordById("conversations", openConv)
			if !c.GetBool("ai_paused") {
				t.Fatal("a human reply must pause the AI")
			}
		},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "reply outside the window is refused", Method: http.MethodPost, URL: "/api/pd/conversations/" + closedConv + "/messages",
		Body: strings.NewReader(`{"body":"Hello"}`), ExpectedStatus: 400, ExpectedContent: []string{"24"},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "private note works outside the window", Method: http.MethodPost, URL: "/api/pd/conversations/" + closedConv + "/messages",
		Body: strings.NewReader(`{"body":"internal","note":true}`), ExpectedStatus: 200,
		ExpectedContent: []string{`"direction":"note"`},
		AfterTestFunc: func(t testing.TB, a *tests.TestApp, _ *http.Response) {
			if count(t, a, "jobs", dbx.HashExp{"kind": "outbound_send"}) != 0 {
				t.Fatal("a note must not be sent")
			}
		},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "multipart reply", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/messages",
		Body:           strings.NewReader("--X\r\nContent-Disposition: form-data; name=\"body\"\r\n\r\nfrom a form\r\n--X--\r\n"),
		Headers:        map[string]string{"Content-Type": "multipart/form-data; boundary=X"},
		ExpectedStatus: 200, ExpectedContent: []string{`"body":"from a form"`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "missing conversation", Method: http.MethodPost, URL: "/api/pd/conversations/nope/messages",
		Body: strings.NewReader(`{"body":"x"}`), ExpectedStatus: 404, ExpectedContent: []string{`"status":404`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "window open", Method: http.MethodGet, URL: "/api/pd/conversations/" + openConv + "/window",
		ExpectedStatus: 200, ExpectedContent: []string{`"open":true`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "window closed", Method: http.MethodGet, URL: "/api/pd/conversations/" + closedConv + "/window",
		ExpectedStatus: 200, ExpectedContent: []string{`"open":false`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "bad status", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/status",
		Body: strings.NewReader(`{"status":"closed"}`), ExpectedStatus: 400, ExpectedContent: []string{"Status must be"},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "resolve emits an event", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/status",
		Body: strings.NewReader(`{"status":"resolved"}`), ExpectedStatus: 200, ExpectedContent: []string{`"status":"resolved"`},
		AfterTestFunc: func(t testing.TB, a *tests.TestApp, _ *http.Response) {
			if count(t, a, "jobs", dbx.HashExp{"kind": events.JobKind}) != 1 {
				t.Fatal("a status change must emit one event")
			}
		},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "assign to unknown user", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/assign",
		Body: strings.NewReader(`{"user_id":"ghost"}`), ExpectedStatus: 400, ExpectedContent: []string{"Unknown user"},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "assign to self", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/assign",
		Body: strings.NewReader(`{"user_id":"` + agentID + `"}`), ExpectedStatus: 200, ExpectedContent: []string{`"assignee":"` + agentID + `"`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "tags are cleaned", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/tags",
		Body: strings.NewReader(`{"tags":[" VIP ","vip","",  "billing"]}`), ExpectedStatus: 200, ExpectedContent: []string{`"tags":["vip","billing"]`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "take over", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/ai",
		Body: strings.NewReader(`{"paused":true}`), ExpectedStatus: 200, ExpectedContent: []string{`"ai_paused":true`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "mark read", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/read",
		ExpectedStatus: 204,
	})
	run(t, agentID, tests.ApiScenario{
		Name: "run agent while AI is off", Method: http.MethodPost, URL: "/api/pd/conversations/" + openConv + "/run-agent",
		Body: strings.NewReader(`{"agent_id":"x"}`), ExpectedStatus: 400, ExpectedContent: []string{"AI is turned off"},
	})
}

func TestAdminRoutes(t *testing.T) {
	run(t, agentID, tests.ApiScenario{
		Name: "agent cannot read secret status", Method: http.MethodGet, URL: "/api/pd/secrets/inboxes/" + inboxID,
		ExpectedStatus: 403, ExpectedContent: []string{"Admins only"},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "admin reads secret status, never values", Method: http.MethodGet, URL: "/api/pd/secrets/inboxes/" + inboxID,
		ExpectedStatus: 200, ExpectedContent: []string{`"access_token":true`, `"app_secret":false`}, NotExpectedContent: []string{`"tok"`},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "admin sets a secret", Method: http.MethodPut, URL: "/api/pd/secrets/inboxes/" + inboxID,
		Body: strings.NewReader(`{"app_secret":" shh "}`), ExpectedStatus: 200, ExpectedContent: []string{`"app_secret":true`},
		AfterTestFunc: func(t testing.TB, a *tests.TestApp, _ *http.Response) {
			c, _ := crypto.New(testutil.EncryptionKey)
			r, _ := a.FindRecordById("inboxes", inboxID)
			if v, _ := secrets.Get(c, r, "app_secret"); v != "shh" {
				t.Fatalf("app_secret = %q", v)
			}
			if raw := r.GetString("app_secret"); !crypto.IsEncrypted(raw) {
				t.Fatal("the secret must be stored encrypted")
			}
		},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "unknown secret field", Method: http.MethodPut, URL: "/api/pd/secrets/inboxes/" + inboxID,
		Body: strings.NewReader(`{"name":"x"}`), ExpectedStatus: 400, ExpectedContent: []string{"Unknown secret field"},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "secrets of other collections are not served", Method: http.MethodGet, URL: "/api/pd/secrets/users/" + adminID,
		ExpectedStatus: 404, ExpectedContent: []string{`"status":404`},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "test credentials", Method: http.MethodPost, URL: "/api/pd/inboxes/" + inboxID + "/test",
		ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "subscribe needs a public URL", Method: http.MethodPost, URL: "/api/pd/inboxes/" + inboxID + "/subscribe",
		ExpectedStatus: 400, ExpectedContent: []string{"PD_PUBLIC_URL"},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "subscribe", Method: http.MethodPost, URL: "/api/pd/inboxes/" + inboxID + "/subscribe",
		TestAppFactory: factory("https://desk.example.test"),
		ExpectedStatus: 200, ExpectedContent: []string{`"ok":true`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "agent cannot test an inbox", Method: http.MethodPost, URL: "/api/pd/inboxes/" + inboxID + "/test",
		ExpectedStatus: 403, ExpectedContent: []string{"Admins only"},
	})
	run(t, "", tests.ApiScenario{
		Name: "config is public", Method: http.MethodGet, URL: "/api/pd/config",
		ExpectedStatus: 200, ExpectedContent: []string{`"public_url"`},
	})
}

func TestCleanTags(t *testing.T) {
	got := api.CleanTags([]string{" A", "a", "", strings.Repeat("x", 51), "b"})
	if strings.Join(got, ",") != "a,b" {
		t.Fatalf("got %v", got)
	}
}

func TestSavedReplyRules(t *testing.T) {
	withReplies := func(tb testing.TB) *tests.TestApp {
		a := factory("")(tb)
		testutil.MustSave(tb, a, "canned_responses", map[string]any{"id": "cannedshared001", "title": "Hi", "shortcut": "hi", "body": "Hello"})
		testutil.MustSave(tb, a, "canned_responses", map[string]any{"id": "cannedadmin0001", "title": "Mine", "shortcut": "mine", "body": "Admin only", "owner": adminID})
		return a
	}
	// Agents see shared replies and their own, never another person's.
	run(t, agentID, tests.ApiScenario{
		Name: "agent lists", Method: http.MethodGet, URL: "/api/collections/canned_responses/records",
		TestAppFactory: withReplies, ExpectedStatus: 200,
		ExpectedContent: []string{`"totalItems":1`, `"cannedshared001"`}, NotExpectedContent: []string{"cannedadmin0001"},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "agent creates own", Method: http.MethodPost, URL: "/api/collections/canned_responses/records",
		Body:           strings.NewReader(`{"title":"Bye","shortcut":"bye","body":"Bye!","owner":"` + agentID + `"}`),
		TestAppFactory: withReplies, ExpectedStatus: 200, ExpectedContent: []string{`"owner":"` + agentID + `"`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "agent cannot create shared", Method: http.MethodPost, URL: "/api/collections/canned_responses/records",
		Body:           strings.NewReader(`{"title":"Bye","shortcut":"bye","body":"Bye!"}`),
		TestAppFactory: withReplies, ExpectedStatus: 400, ExpectedContent: []string{`"data":{}`},
	})
	run(t, agentID, tests.ApiScenario{
		Name: "agent cannot edit shared", Method: http.MethodPatch, URL: "/api/collections/canned_responses/records/cannedshared001",
		Body:           strings.NewReader(`{"body":"changed"}`),
		TestAppFactory: withReplies, ExpectedStatus: 404, ExpectedContent: []string{`"data":{}`},
	})
	run(t, adminID, tests.ApiScenario{
		Name: "admin edits shared", Method: http.MethodPatch, URL: "/api/collections/canned_responses/records/cannedshared001",
		Body:           strings.NewReader(`{"body":"changed"}`),
		TestAppFactory: withReplies, ExpectedStatus: 200, ExpectedContent: []string{`"body":"changed"`},
	})
}
