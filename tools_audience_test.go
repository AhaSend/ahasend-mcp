package ahasendmcp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAudienceTools(t *testing.T) {
	list := "/lists/" + testListID

	runToolCases(t, []toolCase{
		{
			tool: "list_contacts",
			args: map[string]any{
				"email": " Ann@Example.ORG ", "external_id": "crm-1042", "status": "enabled", "subscribed": true,
				"from_time": fixtureTime,
			},
			method: http.MethodGet, path: "/contacts",
			wantQuery: map[string]string{
				"email": "ann@example.org", "external_id": "crm-1042", "status": "enabled", "subscribed": "true",
				"from_time": fixtureTime, "limit": "20",
			},
			resp: page(contactJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testContactID, field(t, out, "contacts.0.id"))
				assert.Equal(t, "pro", field(t, out, "contacts.0.attributes.plan"))
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_contact", args: map[string]any{"contact": "Ann@Example.org"},
			method: http.MethodGet, path: "/contacts/ann@example.org", resp: contactJSON(),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "valid", out["validation_status"])
				assert.Equal(t, "crm-1042", out["external_id"])
				assert.Equal(t, "de", out["language"])
			},
		},
		{
			tool: "create_contact",
			args: map[string]any{
				"email": "Ann@Example.org", "external_id": "crm-1042", "first_name": "Ann", "language": "German",
				"unsubscribed": false, "attributes": map[string]any{"plan": "pro"},
			},
			method: http.MethodPost, path: "/contacts", status: http.StatusCreated, resp: contactJSON(),
			wantBody: map[string]any{
				"email": "ann@example.org", "external_id": "crm-1042", "first_name": "Ann", "language": "German",
				"unsubscribed": false, "attributes": map[string]any{"plan": "pro"},
			},
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, testContactID, out["id"]) },
		},
		{
			tool: "upsert_contacts",
			args: map[string]any{"contacts": []map[string]any{
				{
					"email": "ann@example.org", "external_id": "crm-1042", "last_name": "Lee", "language": "de-AT",
					"attributes": map[string]any{"old": nil},
				},
				{"email": "not-an-address", "external_id": "crm-1043", "language": "fr"},
			}},
			method: http.MethodPost, path: "/contacts/batch",
			resp: map[string]any{
				"object": "list", "created": 0, "updated": 1, "failed": 1,
				"data": []map[string]any{
					{"position": 0, "email": "ann@example.org", "outcome": "updated", "contact": contactJSON()},
					{"position": 1, "email": "not-an-address", "outcome": "failed", "reason": "invalid email"},
				},
			},
			wantBody: map[string]any{"data": []any{
				map[string]any{
					"email": "ann@example.org", "external_id": "crm-1042", "last_name": "Lee", "language": "de-AT",
					"attributes": map[string]any{"old": nil},
				},
				map[string]any{"email": "not-an-address", "external_id": "crm-1043", "language": "fr"},
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(1), out["updated"])
				assert.Equal(t, testContactID, field(t, out, "results.0.contact_id"))
				assert.Equal(t, "invalid email", field(t, out, "results.1.reason"))
			},
		},
		{
			tool: "update_contact",
			args: map[string]any{
				"contact": testContactID, "email": "Ann.Lee@Example.org", "external_id": "crm-2001", "language": "de",
				"unsubscribed": true,
			},
			method: http.MethodPut, path: "/contacts/" + testContactID, resp: contactJSON(),
			wantBody: map[string]any{
				"email": "ann.lee@example.org", "external_id": "crm-2001", "language": "de", "unsubscribed": true,
			},
		},
		{
			tool: "delete_contact", args: map[string]any{"contact": "ann@example.org"},
			method: http.MethodDelete, path: "/contacts/ann@example.org", resp: success("contact deleted"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "contact deleted", out["message"]) },
		},
		{
			tool:   "list_contact_lists",
			args:   map[string]any{"contact": "ann@example.org", "subscription_status": "confirmed"},
			method: http.MethodGet, path: "/contacts/ann@example.org/lists",
			wantQuery: map[string]string{"subscription_status": "confirmed"},
			resp:      page(membershipJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "Newsletter", field(t, out, "memberships.0.list_name"))
				assert.Equal(t, "confirmed", field(t, out, "memberships.0.subscription_status"))
			},
		},
		{
			tool: "list_lists", args: map[string]any{"name": "news"},
			method: http.MethodGet, path: "/lists", wantQuery: map[string]string{"name": "news"},
			resp: page(listJSON(testListID, "Newsletter", 120)),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(120), field(t, out, "lists.0.contact_count"))
			},
		},
		{
			tool: "get_list", args: map[string]any{"list_id": testListID},
			method: http.MethodGet, path: list, resp: listJSON(testListID, "Newsletter", 120),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "Newsletter", out["name"]) },
		},
		{
			tool: "create_list", args: map[string]any{"name": "Newsletter", "tags": []string{"news"}},
			method: http.MethodPost, path: "/lists", status: http.StatusCreated, resp: listJSON(testListID, "Newsletter", 0),
			wantBody: map[string]any{"name": "Newsletter", "tags": []any{"news"}},
			check:    func(t *testing.T, out map[string]any) { assert.Equal(t, testListID, out["id"]) },
		},
		{
			tool: "update_list", args: map[string]any{"list_id": testListID, "description": "Weekly", "tags": []string{}},
			method: http.MethodPut, path: list, resp: listJSON(testListID, "Newsletter", 120),
			wantBody: map[string]any{"description": "Weekly", "tags": []any{}},
		},
		{
			tool: "delete_list", args: map[string]any{"list_id": testListID},
			method: http.MethodDelete, path: list, resp: success("list deleted"),
		},
		{
			tool:   "list_list_contacts",
			args:   map[string]any{"list_id": testListID, "email": "ANN@example.org", "subscription_status": "unsubscribed"},
			method: http.MethodGet, path: list + "/contacts",
			wantQuery: map[string]string{"email": "ann@example.org", "subscription_status": "unsubscribed"},
			noQuery:   []string{"include_contacts"},
			resp:      page(membershipJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testContactID, field(t, out, "memberships.0.contact_id"))
			},
		},
		{
			tool:   "add_contacts_to_list",
			args:   map[string]any{"list_id": testListID, "contacts": []string{testContactID, "Bob@Example.org"}},
			method: http.MethodPost, path: list + "/contacts/batch",
			resp: map[string]any{
				"object": "list", "added": 1, "skipped": 0, "failed": 1,
				"data": []map[string]any{
					{"position": 0, "id": testContactID, "outcome": "added", "membership": membershipJSON()},
					{"position": 1, "email": "bob@example.org", "outcome": "not_found", "reason": "contact not found"},
				},
			},
			wantBody: map[string]any{"data": []any{
				map[string]any{"id": testContactID},
				map[string]any{"email": "bob@example.org"},
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(1), out["added"])
				assert.Equal(t, testContactID, field(t, out, "results.0.contact"))
				assert.Equal(t, "not_found", field(t, out, "results.1.outcome"))
			},
		},
		{
			tool:   "upsert_list_contact",
			args:   map[string]any{"list_id": testListID, "contact": "ann@example.org", "subscription_status": "unsubscribed"},
			method: http.MethodPut, path: list + "/contacts/ann@example.org", resp: membershipJSON(),
			wantBody: map[string]any{"subscription_status": "unsubscribed"},
			check:    func(t *testing.T, out map[string]any) { assert.Equal(t, testListID, out["list_id"]) },
		},
		{
			tool:   "remove_contact_from_list",
			args:   map[string]any{"list_id": testListID, "contact": testContactID},
			method: http.MethodDelete, path: list + "/contacts/" + testContactID, resp: success("contact removed"),
		},
	})
}

// In upsert_contacts an empty external_id or language removes it from a
// contact that exists, so it is sent as ""; an entry without the field leaves
// it as it is, so it sends no key.
func TestUpsertContactsClearOnlyWhenEmpty(t *testing.T) {
	for _, key := range []string{"external_id", "language"} {
		t.Run(key, func(t *testing.T) {
			runToolCases(t, []toolCase{{
				tool: "upsert_contacts",
				args: map[string]any{"contacts": []map[string]any{
					{"email": "ann@example.org", key: ""},
					{"email": "bob@example.org"},
				}},
				method: http.MethodPost, path: "/contacts/batch",
				resp: map[string]any{"object": "list", "created": 0, "updated": 2, "failed": 0, "data": []map[string]any{}},
				wantBody: map[string]any{"data": []any{
					map[string]any{"email": "ann@example.org", key: ""},
					map[string]any{"email": "bob@example.org"},
				}},
			}})
		})
	}
}

func TestContactToolsRefuseAnEmptyContact(t *testing.T) {
	f := newFakeAPI(t)
	cs := connect(t, testOptions(t, f))
	text := requireToolError(t, callTool(t, cs, "get_contact", map[string]any{"contact": " "}))
	assert.Contains(t, text, "contact")
	assert.Empty(t, f.calls())
}

func TestAddContactsToListRefusesAMalformedID(t *testing.T) {
	f := newFakeAPI(t)
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Recorder = rec
	cs := connect(t, opts)

	malformed := "6d4e5f6a-7b8c-4d9e-8f0a-2b3c4d5e6fzz"
	text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
		"list_id": testListID, "contacts": []string{"ann@example.org", malformed},
	}))
	assert.Contains(t, text, "contacts[1]")
	assert.Contains(t, text, "malformed contact ID")
	assert.Empty(t, f.calls())
	assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
}

func TestAddContactsToListReturnsEachMembershipStatus(t *testing.T) {
	f := newFakeAPI(t)
	unsubscribed := membershipJSON()
	unsubscribed["subscription_status"] = "unsubscribed"
	f.handle("POST "+apiPath("/lists/"+testListID+"/contacts/batch"), http.StatusOK, map[string]any{
		"object": "list", "added": 1, "skipped": 1, "failed": 0,
		"data": []map[string]any{
			{"position": 0, "email": "bob@example.org", "outcome": "added", "membership": membershipJSON()},
			{"position": 1, "email": "ann@example.org", "outcome": "already_member", "membership": unsubscribed},
		},
	})
	cs := connect(t, testOptions(t, f))

	out := decode[map[string]any](t, callTool(t, cs, "add_contacts_to_list", map[string]any{
		"list_id": testListID, "contacts": []string{"bob@example.org", "ann@example.org"},
	}))

	assert.Equal(t, "confirmed", field(t, out, "results.0.subscription_status"))
	assert.Equal(t, "already_member", field(t, out, "results.1.outcome"))
	assert.Equal(t, "unsubscribed", field(t, out, "results.1.subscription_status"))
}

func TestUpsertContactsReturnsEachContact(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool:   "upsert_contacts",
		args:   map[string]any{"contacts": []map[string]any{{"email": "ann@example.org"}, {"email": "not-an-address"}}},
		method: http.MethodPost, path: "/contacts/batch",
		resp: map[string]any{
			"object": "list", "created": 1, "updated": 0, "failed": 1,
			"data": []map[string]any{
				{"position": 0, "email": "ann@example.org", "outcome": "created", "contact": contactJSON()},
				{"position": 1, "email": "not-an-address", "outcome": "failed", "reason": "invalid email"},
			},
		},
		wantBody: map[string]any{"data": []any{
			map[string]any{"email": "ann@example.org"},
			map[string]any{"email": "not-an-address"},
		}},
		check: func(t *testing.T, out map[string]any) {
			assert.Equal(t, testContactID, field(t, out, "results.0.contact.id"))
			assert.Equal(t, "Ann", field(t, out, "results.0.contact.first_name"))
			assert.Equal(t, "enabled", field(t, out, "results.0.contact.status"))
			assert.Equal(t, "valid", field(t, out, "results.0.contact.validation_status"))
			assert.Equal(t, "pro", field(t, out, "results.0.contact.attributes.plan"))
			assert.Equal(t, fixtureTime, field(t, out, "results.0.contact.updated_at"))
			assert.NotContains(t, field(t, out, "results.1"), "contact")
		},
	}})
}

func TestAddContactsToListReturnsEachMembership(t *testing.T) {
	membership := membershipJSON()
	delete(membership, "list") // a batch result's membership carries no list
	membership["updated_at"] = "2026-10-03T08:00:00Z"
	runToolCases(t, []toolCase{{
		tool:   "add_contacts_to_list",
		args:   map[string]any{"list_id": testListID, "contacts": []string{"ann@example.org", "bob@example.org"}},
		method: http.MethodPost, path: "/lists/" + testListID + "/contacts/batch",
		resp: map[string]any{
			"object": "list", "added": 1, "skipped": 0, "failed": 1,
			"data": []map[string]any{
				{"position": 0, "email": "ann@example.org", "outcome": "added", "membership": membership},
				{"position": 1, "email": "bob@example.org", "outcome": "not_found", "reason": "contact not found"},
			},
		},
		wantBody: map[string]any{"data": []any{
			map[string]any{"email": "ann@example.org"},
			map[string]any{"email": "bob@example.org"},
		}},
		check: func(t *testing.T, out map[string]any) {
			assert.Equal(t, testListID, field(t, out, "results.0.membership.list_id"))
			assert.Equal(t, testContactID, field(t, out, "results.0.membership.contact_id"))
			assert.Equal(t, "ann@example.org", field(t, out, "results.0.membership.email"))
			assert.Equal(t, "confirmed", field(t, out, "results.0.membership.subscription_status"))
			assert.Equal(t, fixtureTime, field(t, out, "results.0.membership.subscribed_at"))
			assert.Equal(t, fixtureTime, field(t, out, "results.0.membership.created_at"))
			assert.Equal(t, "2026-10-03T08:00:00Z", field(t, out, "results.0.membership.updated_at"))
			assert.NotContains(t, field(t, out, "results.0.membership"), "list_name")
			assert.NotContains(t, field(t, out, "results.1"), "membership")
		},
	}})
}

func TestMembershipOutputHasItsUpdateTimeAndTheListDetails(t *testing.T) {
	membership := membershipJSON()
	membership["updated_at"] = "2026-10-03T08:00:00Z"
	membership["list"].(map[string]any)["description"] = "Monthly news"
	membership["list"].(map[string]any)["tags"] = []string{"news", "monthly"}
	runToolCases(t, []toolCase{
		{
			tool: "list_contact_lists", args: map[string]any{"contact": "ann@example.org"},
			method: http.MethodGet, path: "/contacts/ann@example.org/lists", resp: page(membership),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "2026-10-03T08:00:00Z", field(t, out, "memberships.0.updated_at"))
				assert.Equal(t, "Monthly news", field(t, out, "memberships.0.list_description"))
				assert.Equal(t, []any{"news", "monthly"}, field(t, out, "memberships.0.list_tags"))
			},
		},
		{
			tool:   "upsert_list_contact",
			args:   map[string]any{"list_id": testListID, "contact": "ann@example.org"},
			method: http.MethodPut, path: "/lists/" + testListID + "/contacts/ann@example.org",
			resp: func() map[string]any {
				m := membershipJSON()
				delete(m, "list")
				m["updated_at"] = "2026-10-03T08:00:00Z"
				return m
			}(),
			wantBody: map[string]any{},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "2026-10-03T08:00:00Z", out["updated_at"])
				assert.NotContains(t, out, "list_description")
				assert.NotContains(t, out, "list_tags")
			},
		},
	})
}
