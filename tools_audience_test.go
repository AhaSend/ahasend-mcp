package ahasendmcp

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestListToolsReadAndWriteTheOptIn(t *testing.T) {
	list := "/lists/" + testListID
	double := listJSON(testListID, "Newsletter", 0)
	double["opt_in"] = "double"
	double["form_id"] = testFormID

	runToolCases(t, []toolCase{
		{
			tool: "get_list", args: map[string]any{"list_id": testListID},
			method: http.MethodGet, path: list, resp: double,
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "double", out["opt_in"])
				assert.Equal(t, testFormID, out["form_id"])
			},
		},
		{
			tool:   "create_list",
			args:   map[string]any{"name": "Newsletter", "opt_in": "double", "form_id": testFormID},
			method: http.MethodPost, path: "/lists", status: http.StatusCreated, resp: double,
			wantBody: map[string]any{"name": "Newsletter", "opt_in": "double", "form_id": testFormID},
		},
		{
			tool: "update_list", args: map[string]any{"list_id": testListID, "opt_in": "single"},
			method: http.MethodPut, path: list, resp: listJSON(testListID, "Newsletter", 0),
			wantBody: map[string]any{"opt_in": "single"},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "single", out["opt_in"])
				assert.NotContains(t, out, "form_id")
			},
		},
		{
			tool: "update_list", args: map[string]any{"list_id": testListID, "form_id": testFormID},
			method: http.MethodPut, path: list, resp: double,
			wantBody: map[string]any{"form_id": testFormID},
		},
	})

	t.Run("a malformed form_id is refused", func(t *testing.T) {
		f := newFakeAPI(t)
		cs := connect(t, testOptions(t, f))
		text := requireToolError(t, callTool(t, cs, "create_list", map[string]any{"name": "News", "form_id": "signup"}))
		assert.Contains(t, text, "form_id must be an ID")
		assert.Empty(t, f.calls())
	})
}

func TestMembershipsShowTheListOptIn(t *testing.T) {
	membership := membershipJSON()
	list := membership["list"].(map[string]any)
	list["opt_in"] = "double"
	list["form_id"] = testFormID
	runToolCases(t, []toolCase{{
		tool: "list_contact_lists", args: map[string]any{"contact": "ann@example.org"},
		method: http.MethodGet, path: "/contacts/ann@example.org/lists", resp: page(membership),
		check: func(t *testing.T, out map[string]any) {
			assert.Equal(t, "double", field(t, out, "memberships.0.list_opt_in"))
			assert.Equal(t, testFormID, field(t, out, "memberships.0.list_form_id"))
		},
	}})
}

func TestListAddsSendTheStatusAndSayWhetherAnEmailGoesOut(t *testing.T) {
	membership := membershipJSON()
	membership["subscription_status"] = "unconfirmed"
	runToolCases(t, []toolCase{
		{
			tool: "add_contacts_to_list",
			args: map[string]any{
				"list_id": testListID, "contacts": []string{testContactID, "bob@example.org"},
				"subscription_status": "unconfirmed",
			},
			method: http.MethodPost, path: "/lists/" + testListID + "/contacts/batch",
			resp: map[string]any{
				"object": "list", "added": 1, "skipped": 1, "failed": 0,
				"data": []map[string]any{
					{"position": 0, "id": testContactID, "outcome": "added", "membership": membership, "confirmation_email": true},
					{"position": 1, "email": "bob@example.org", "outcome": "already_member", "membership": membershipJSON(), "confirmation_email": false},
				},
			},
			wantBody: map[string]any{"data": []any{
				map[string]any{"id": testContactID, "subscription_status": "unconfirmed"},
				map[string]any{"email": "bob@example.org", "subscription_status": "unconfirmed"},
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, true, field(t, out, "results.0.confirmation_email"))
				assert.Equal(t, "unconfirmed", field(t, out, "results.0.subscription_status"))
				assert.Equal(t, false, field(t, out, "results.1.confirmation_email"))
			},
		},
		{
			tool:   "upsert_list_contact",
			args:   map[string]any{"list_id": testListID, "contact": "ann@example.org"},
			method: http.MethodPut, path: "/lists/" + testListID + "/contacts/ann@example.org",
			resp: map[string]any{
				"object": "list_contact", "list_id": testListID, "contact_id": testContactID, "email": "ann@example.org",
				"subscription_status": "unconfirmed", "subscribed_at": nil, "unsubscribed_at": nil,
				"created_at": fixtureTime, "updated_at": fixtureTime, "confirmation_email": true, "consent_record_id": nil,
			},
			wantBody: map[string]any{},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "unconfirmed", out["subscription_status"])
				assert.Equal(t, true, out["confirmation_email"])
				assert.Equal(t, testContactID, out["contact_id"])
			},
		},
	})
}

// contactEmails returns n contact email addresses.
func contactEmails(n int) []string {
	out := make([]string, 0, n)
	for i := range n {
		out = append(out, fmt.Sprintf("c%d@example.org", i))
	}
	return out
}

func emptyBatchResult() map[string]any {
	return map[string]any{"object": "list", "added": 0, "skipped": 0, "failed": 0, "data": []map[string]any{}}
}

func TestAddContactsToListLimitsConfirmationEmails(t *testing.T) {
	list := apiPath("/lists/" + testListID)
	batch := list + "/contacts/batch"
	double := listJSON(testListID, "Newsletter", 0)
	double["opt_in"] = "double"
	double["form_id"] = testFormID

	t.Run("a double list refuses a call over the limit", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusOK, double)
		rec := &fakeRecorder{}
		opts := testOptions(t, f)
		opts.Recorder = rec
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51),
		}))
		assert.Equal(t, `List "Newsletter" has opt_in double, so each new member gets a confirmation email, `+
			"and one call that can send it may add at most 50 contacts; this call has 51. Tell the user how many "+
			"people would get a confirmation email, and ask them before adding more in further calls. Name "+
			"subscription_status confirmed only for people who already agreed; those can also be imported in the "+
			"dashboard, which adds them as confirmed. Others sign up themselves through the form's link or the form "+
			"on the user's website.", text)
		assert.NotContains(t, text, "campaign")
		assert.Equal(t, http.MethodGet, f.onlyCall(t).Method, "only the list is read")
		assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
	})

	t.Run("unconfirmed counts as a status that sends the email", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusOK, double)
		cs := connect(t, testOptions(t, f))

		requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51), "subscription_status": "unconfirmed",
		}))
		assert.Len(t, f.calls(), 1)
	})

	t.Run("a single list takes the call", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusOK, listJSON(testListID, "Newsletter", 0))
		f.handle("POST "+batch, http.StatusOK, emptyBatchResult())
		cs := connect(t, testOptions(t, f))

		res := callTool(t, cs, "add_contacts_to_list", map[string]any{"list_id": testListID, "contacts": contactEmails(51)})
		assert.False(t, res.IsError, resultText(res))
		calls := f.calls()
		if assert.Len(t, calls, 2) {
			assert.Equal(t, http.MethodGet, calls[0].Method)
			assert.Equal(t, batch, calls[1].Path)
		}
	})

	t.Run("a call within the limit does not read the list", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("POST "+batch, http.StatusOK, emptyBatchResult())
		cs := connect(t, testOptions(t, f))

		res := callTool(t, cs, "add_contacts_to_list", map[string]any{"list_id": testListID, "contacts": contactEmails(50)})
		assert.False(t, res.IsError, resultText(res))
		assert.Equal(t, batch, f.onlyCall(t).Path)
	})

	for _, status := range []string{"confirmed", "unsubscribed"} {
		t.Run(status+" sends no email, so it has no limit", func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("POST "+batch, http.StatusOK, emptyBatchResult())
			cs := connect(t, testOptions(t, f))

			res := callTool(t, cs, "add_contacts_to_list", map[string]any{
				"list_id": testListID, "contacts": contactEmails(51), "subscription_status": status,
			})
			assert.False(t, res.IsError, resultText(res))
			assert.Equal(t, batch, f.onlyCall(t).Path)
		})
	}

	t.Run("a connection without lists:read takes the list for a double one", func(t *testing.T) {
		f := newFakeAPI(t)
		opts := testOptions(t, f)
		opts.Scopes = []string{"lists:write"}
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51),
		}))
		assert.Contains(t, text, "This connection may not read the list")
		assert.Empty(t, f.calls())
	})

	t.Run("with unknown scopes a refused read takes the list for a double one", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusForbidden, map[string]any{"message": "missing scope lists:read"})
		cs := connect(t, testOptions(t, f))

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51),
		}))
		assert.Contains(t, text, "This connection may not read the list")
		assert.Len(t, f.calls(), 1)
	})

	t.Run("with lists:read a refused read is the answer", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusForbidden, map[string]any{"message": "insufficient permissions for the required scope"})
		opts := testOptions(t, f)
		opts.Scopes = []string{"lists:read", "lists:write"}
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51),
		}))
		assert.Contains(t, text, "AhaSend refused the request: insufficient permissions for the required scope.")
		assert.NotContains(t, text, "may not read the list")
		assert.Len(t, f.calls(), 1, "nothing is added")
	})

	t.Run("a failed read of the list is the answer", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusNotFound, map[string]any{"message": "list not found"})
		cs := connect(t, testOptions(t, f))

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(51),
		}))
		assert.Equal(t, "Not found in this AhaSend account: list not found.", text)
		assert.Len(t, f.calls(), 1)
	})

	t.Run("the limit follows the options", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+list, http.StatusOK, double)
		opts := testOptions(t, f)
		opts.MaxRecipientsPerSend = 2
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "add_contacts_to_list", map[string]any{
			"list_id": testListID, "contacts": contactEmails(3),
		}))
		assert.Contains(t, text, "at most 2 contacts; this call has 3")
	})
}

func TestAddContactsToListDescriptionNamesTheLimit(t *testing.T) {
	opts := testOptions(t, newFakeAPI(t))
	opts.MaxRecipientsPerSend = 7
	res, err := connect(t, opts).ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tl := range res.Tools {
		if tl.Name == "add_contacts_to_list" {
			assert.Contains(t, tl.Description, "takes at most 7 contacts")
			assert.Contains(t, tl.Description, doubleOptInNote)
			return
		}
	}
	t.Fatal("add_contacts_to_list is not listed")
}

func TestListAddDescriptionsSayWhoGetsAnEmail(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{"add_contacts_to_list", "upsert_list_contact"} {
		assert.Contains(t, descriptions[name], doubleOptInNote, name)
		assert.NotContains(t, descriptions[name], "as confirmed members", name)
	}
	for _, name := range []string{"create_list", "update_list"} {
		assert.Contains(t, descriptions[name], listOptInNote, name)
	}
	assert.Contains(t, doubleOptInNote, "Each confirmation email counts as an email of the account's plan.")
	assert.Contains(t, doubleOptInNote, "Add contacts to a double list only when they asked to join")
	assert.Contains(t, doubleOptInNote, "while AhaSend blocks it")
	upsert := descriptions["upsert_list_contact"]
	assert.Contains(t, upsert, "a member who unsubscribed from the list gets the email only with unconfirmed, "+
		"while a new member who unsubscribed from everything gets it also without a status")
	assert.Contains(t, upsert, "Either is right only when that person asked to come back")
	assert.Contains(t, upsert, "don't call this tool in a loop around that tool's limit")
	assert.Contains(t, descriptions["update_list"], "Change opt_in only when the user asks: with single, adds "+
		"confirm people without any email or proof.")
	add := descriptions["add_contacts_to_list"]
	assert.Contains(t, add, "A new member who unsubscribed from everything gets the email too, also without a "+
		"status, and comes back when they confirm; adding such a contact is right only when that person asked to "+
		"come back")
	assert.NotContains(t, add, "from the list or from everything", "the batch never changes a member on the list")
	assert.Contains(t, add, "tell the user how many people would get a confirmation email and ask them")
	assert.Contains(t, add, "People who already agreed can be imported in the dashboard")
	assert.NotContains(t, add, "with a campaign")
}

func TestToolsThatReturnContactsSayTheyHoldStrangersText(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{
		"list_contacts", "get_contact", "upsert_contacts", "update_contact", "list_list_contacts",
		"preview_segment", "list_segment_contacts", "simulate_automation", "list_automation_runs",
		"get_automation_run", "list_contact_automation_runs", "list_events", "list_campaign_recipients",
	} {
		assert.Contains(t, descriptions[name], contactStrangerNote, name)
	}
}
