package ahasendmcp

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testFormID          = "6a4b5c6d-7e8f-4a9b-8c0d-d6e7f8091a2b"
	testConsentRecordID = "7b5c6d7e-8f9a-4b0c-9d1e-e7f8091a2b3c"
	testSignupID        = "8c6d7e8f-9a0b-4c1d-8e2f-f8091a2b3c4d"
	testSignupMessageID = "9d7e8f9a-0b1c-4d2e-9f3a-091a2b3c4d5e"
)

// formJSON is a live double opt-in form in English and German as the API
// returns it, with a publish that runs.
func formJSON() map[string]any {
	return map[string]any{
		"object": "form", "id": testFormID, "page_name": "news", "name": "Newsletter sign-up", "language": "en",
		"state": "live", "list_ids": []string{testListID}, "let_choose": false,
		"from": map[string]any{"email": "news@mail.example.com", "name": "Example News"},
		"content": map[string]any{
			"show_logo": true, "overline": "", "heading": "Get our monthly news", "text": "One email a month.",
			"fields": []map[string]any{
				{"source": "email", "label": "Email", "placeholder": "you@example.com", "type": "text", "required": true, "options": []string{}},
				{"source": "contact_field", "key": "plan", "label": "Plan", "placeholder": "", "type": "select", "required": false, "options": []string{"free", "pro"}},
			},
			"button": "Sign up", "consent": "Yes, send me the monthly news.", "consent_box": true,
			"privacy_url": "https://example.com/privacy", "notes": "",
			"footer": []map[string]any{{"label": "Imprint", "url": "https://example.com/imprint"}},
		},
		"design": map[string]any{
			"background": "#ffffff", "image": nil, "image_place": "behind", "image_shade": 40,
			"logo": "https://media.example.com/logo.png", "card": true, "card_color": "#f5f5f5", "text": "#111111",
			"accent": "#0055ff", "button": "#0055ff", "button_text": "#ffffff", "field_background": "#ffffff",
			"field_border": "#cccccc", "heading_font": "inter", "body_font": "inter", "heading_size": "m",
			"logo_size": "s", "align": "center", "corners": 8, "button_place": "below", "embed_layout": "full",
			"embed_clear": false,
		},
		"opt_in": "double", "single_accepted_by": "", "single_accepted_at": nil,
		"texts": map[string]any{
			"inbox_heading": "Check your inbox", "inbox_text": "We sent you an email.",
			"email_subject": "Confirm your sign-up", "email_text": "Press the button to confirm.",
			"email_button": "Confirm", "thanks_heading": "Thank you", "thanks_text": "You are on the list.",
		},
		"translations": map[string]any{"de": map[string]any{
			"content": map[string]any{
				"overline": "", "heading": "Unsere Neuigkeiten", "text": "Eine E-Mail im Monat.", "button": "Anmelden",
				"consent": "Ja, schickt mir die Neuigkeiten.", "notes": "",
				"fields": map[string]any{
					"email":      map[string]any{"label": "E-Mail", "placeholder": "du@example.com"},
					"field_plan": map[string]any{"label": "Tarif", "placeholder": ""},
				},
			},
			"texts": map[string]any{
				"inbox_heading": "Sieh in dein Postfach", "inbox_text": "Wir haben dir eine E-Mail geschickt.",
				"email_subject": "Bitte bestätigen", "email_text": "Drücke auf den Knopf.",
				"email_button": "Bestätigen", "thanks_heading": "Danke", "thanks_text": "Du bist auf der Liste.",
			},
			"unsubscribe_page": map[string]any{"texts": map[string]any{"done": "Bis bald"}},
		}},
		"unsubscribe_page": map[string]any{
			"enabled": true, "texts": map[string]any{"heading": "Leave our news?", "note": ""},
		},
		"after": "message", "redirect_url": "",
		"urls": map[string]any{
			"page": "https://subscribe.mail.example.com/f/news", "embed_script": "https://subscribe.mail.example.com/f/news.js",
		},
		"embed_code":          `<script src="https://subscribe.mail.example.com/f/news.js"></script>`,
		"html_code":           `<form action="https://subscribe.mail.example.com/f/news" method="post"></form>`,
		"unpublished_changes": true, "published_at": fixtureTime,
		"publish": map[string]any{"status": "publishing", "message": "The form is being checked."},
		"signups": 12, "confirmations": 9,
		"created_at": fixtureTime, "updated_at": fixtureTime,
	}
}

// formSignupJSON is a sign-up with the form that waits for its confirmation,
// for an address that no contact joined with yet.
func formSignupJSON() map[string]any {
	return map[string]any{
		"object": "form_signup", "id": testSignupID, "form_id": testFormID, "source": "form", "status": "waiting",
		"email": "ann@example.org", "contact_id": nil, "page_url": "https://example.com/news",
		"signed_up_at": fixtureTime, "confirmed_at": nil, "expires_at": "2026-10-22T10:00:00Z", "sandbox": false,
		"last_confirmation_email": map[string]any{
			"status": "sent", "reason": nil, "message_id": testSignupMessageID, "sent_at": "2026-10-01T10:00:05Z",
		},
	}
}

// consentRecordJSON is a record of a form sign-up whose consent ended for
// one of its two lists.
func consentRecordJSON() map[string]any {
	return map[string]any{
		"object": "consent_record", "id": testConsentRecordID, "source": "form",
		"form_id": testFormID, "form_name": "Newsletter sign-up", "contact_id": testContactID, "contact_exists": true,
		"email": "ann@example.org", "language": "en", "consent_text": "Yes, send me the monthly news.",
		"consent_box": true, "page_url": "https://example.com/news", "signed_up_at": fixtureTime,
		"signup_ip": "203.0.113.7",
		"confirmation_email": map[string]any{
			"from_email": "news@mail.example.com", "from_name": "Example News", "subject": "Confirm your sign-up",
			"text": "Press the button to confirm: [confirm link]", "sent_at": []string{fixtureTime},
		},
		"confirmed_at": "2026-10-01T10:05:00Z", "confirmed_ip": "203.0.113.8",
		"lists": []map[string]any{
			{"list_id": testListID, "list_name": "Newsletter", "ended_at": nil, "end_reason": nil},
			{"list_id": testList2ID, "list_name": "Offers", "ended_at": "2026-11-01T08:00:00Z", "end_reason": "unsubscribed"},
		},
		"kept_until": nil, "created_at": "2026-10-01T10:05:00Z",
	}
}

func TestFormTools(t *testing.T) {
	form := "/forms/" + testFormID

	runToolCases(t, []toolCase{
		{
			tool: "list_forms", args: map[string]any{"limit": 5, "cursor": "abc"},
			method: http.MethodGet, path: "/forms", wantQuery: map[string]string{"limit": "5", "after": "abc"},
			resp: page(formJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testFormID, field(t, out, "forms.0.id"))
				assert.Equal(t, "live", field(t, out, "forms.0.state"))
				assert.Equal(t, "double", field(t, out, "forms.0.opt_in"))
				assert.Equal(t, []any{testListID}, field(t, out, "forms.0.list_ids"))
				assert.Equal(t, "https://subscribe.mail.example.com/f/news", field(t, out, "forms.0.page_url"))
				assert.Equal(t, "publishing", field(t, out, "forms.0.publish.status"))
				assert.Equal(t, float64(9), field(t, out, "forms.0.confirmations"))
				for _, key := range []string{
					"content", "design", "texts", "translations", "unsubscribe_page", "embed_code", "html_code",
				} {
					assert.NotContains(t, field(t, out, "forms.0"), key, "list results hold no %s", key)
				}
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_form", args: map[string]any{"form_id": testFormID},
			method: http.MethodGet, path: form, resp: formJSON(),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "Newsletter sign-up", out["name"])
				assert.Equal(t, "news@mail.example.com", field(t, out, "from.email"))
				assert.Equal(t, "Yes, send me the monthly news.", field(t, out, "content.consent"))
				assert.Equal(t, "plan", field(t, out, "content.fields.1.key"))
				assert.Equal(t, []any{"free", "pro"}, field(t, out, "content.fields.1.options"))
				assert.Equal(t, "Imprint", field(t, out, "content.footer.0.label"))
				assert.Equal(t, "https://media.example.com/logo.png", field(t, out, "design.logo"))
				assert.NotContains(t, out["design"], "image", "a missing picture is left out")
				assert.Equal(t, float64(8), field(t, out, "design.corners"))
				assert.Equal(t, "Confirm your sign-up", field(t, out, "texts.email_subject"))
				assert.Equal(t, "Ja, schickt mir die Neuigkeiten.", field(t, out, "translations.de.content.consent"))
				assert.Equal(t, "Tarif", field(t, out, "translations.de.content.fields.field_plan.label"))
				assert.Equal(t, "Bitte bestätigen", field(t, out, "translations.de.texts.email_subject"))
				assert.Equal(t, map[string]any{"done": "Bis bald"}, field(t, out, "translations.de.unsubscribe_page.texts"))
				assert.Equal(t, map[string]any{
					"enabled": true, "texts": map[string]any{"heading": "Leave our news?", "note": ""},
				}, out["unsubscribe_page"], "an empty text of the page hides its line, so it is kept")
				assert.Equal(t, "https://subscribe.mail.example.com/f/news.js", field(t, out, "urls.embed_script"))
				assert.Contains(t, out["embed_code"], "<script")
				assert.Contains(t, out["html_code"], "<form")
				assert.Equal(t, true, out["unpublished_changes"])
				assert.Equal(t, "The form is being checked.", field(t, out, "publish.message"))
				assert.Equal(t, fixtureTime, out["published_at"])
				assert.Equal(t, float64(12), out["signups"])
				assert.Equal(t, float64(9), out["confirmations"])
				assert.NotContains(t, out, "single_accepted_by")
				assert.NotContains(t, out, "single_accepted_at")
			},
		},
		{
			tool: "create_form",
			args: map[string]any{
				"name": " Newsletter sign-up ", "list_ids": []string{testListID},
				"from": map[string]any{"email": "news@mail.example.com"},
			},
			method: http.MethodPost, path: "/forms", status: http.StatusCreated, resp: formJSON(),
			wantBody: map[string]any{
				"name": "Newsletter sign-up", "list_ids": []any{testListID},
				"from": map[string]any{"email": "news@mail.example.com"},
			},
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, testFormID, out["id"]) },
		},
		{
			tool:   "update_form",
			args:   map[string]any{"form_id": testFormID, "design": map[string]any{"button": "#ff3300"}},
			method: http.MethodPut, path: form, resp: formJSON(),
			wantBody: map[string]any{"design": map[string]any{"button": "#ff3300"}},
		},
		{
			tool: "publish_form", args: map[string]any{"form_id": testFormID},
			method: http.MethodPost, path: form + "/publish", resp: formJSON(),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "publishing", field(t, out, "publish.status")) },
		},
		{
			tool: "turn_on_form", args: map[string]any{"form_id": testFormID},
			method: http.MethodPost, path: form + "/turn-on", resp: formJSON(),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "live", out["state"]) },
		},
		{
			tool: "turn_off_form", args: map[string]any{"form_id": testFormID},
			method: http.MethodPost, path: form + "/turn-off",
			resp: func() map[string]any {
				f := formJSON()
				f["state"] = "off"
				f["publish"] = nil
				return f
			}(),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "off", out["state"])
				assert.NotContains(t, out, "publish")
			},
		},
		{
			tool: "delete_form", args: map[string]any{"form_id": testFormID},
			method: http.MethodDelete, path: form, resp: success("form deleted"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "form deleted", out["message"]) },
		},
		{
			tool: "list_form_signups", args: map[string]any{"form_id": testFormID},
			method: http.MethodGet, path: form + "/signups", wantQuery: map[string]string{"limit": "20"},
			noQuery: []string{"email", "status", "from_time", "to_time", "after"},
			resp:    page(formSignupJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, map[string]any{
					"id": testSignupID, "form_id": testFormID, "source": "form", "status": "waiting",
					"email": "ann@example.org", "page_url": "https://example.com/news", "signed_up_at": fixtureTime,
					"expires_at": "2026-10-22T10:00:00Z", "sandbox": false,
					"last_confirmation_email": map[string]any{
						"status": "sent", "message_id": testSignupMessageID, "sent_at": "2026-10-01T10:00:05Z",
					},
				}, field(t, out, "signups.0"), "a waiting sign-up has no contact and no confirmation")
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "list_consent_records", args: map[string]any{"email": " Ann@Example.ORG "},
			method: http.MethodGet, path: "/consent-records",
			wantQuery: map[string]string{"email": "ann@example.org", "limit": "20"},
			noQuery:   []string{"contact_id", "list_id", "form_id", "from_time", "to_time"},
			resp:      page(consentRecordJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testConsentRecordID, field(t, out, "consent_records.0.id"))
				assert.Equal(t, "Yes, send me the monthly news.", field(t, out, "consent_records.0.consent_text"))
				assert.Equal(t, "unsubscribed", field(t, out, "consent_records.0.lists.1.end_reason"))
				assert.NotContains(t, field(t, out, "consent_records.0"), "confirmation_email",
					"list results hold no confirmation email")
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_consent_record", args: map[string]any{"consent_record_id": testConsentRecordID},
			method: http.MethodGet, path: "/consent-records/" + testConsentRecordID, resp: consentRecordJSON(),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "form", out["source"])
				assert.Equal(t, testFormID, out["form_id"])
				assert.Equal(t, testContactID, out["contact_id"])
				assert.Equal(t, true, out["contact_exists"])
				assert.Equal(t, "203.0.113.7", out["signup_ip"])
				assert.Equal(t, "Confirm your sign-up", field(t, out, "confirmation_email.subject"))
				assert.Equal(t, []any{fixtureTime}, field(t, out, "confirmation_email.sent_at"))
				assert.Equal(t, "2026-10-01T10:05:00Z", out["confirmed_at"])
				assert.NotContains(t, field(t, out, "lists.0"), "end_reason", "an open consent has no end")
				assert.Equal(t, "2026-11-01T08:00:00Z", field(t, out, "lists.1.ended_at"))
				assert.NotContains(t, out, "kept_until")
			},
		},
	})
}

func TestListFormSignupsSendsItsFilters(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool: "list_form_signups",
		args: map[string]any{
			"form_id": testFormID, "email": " Ann@Example.ORG ", "status": " joined ",
			"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T23:59:59.5+02:00", "limit": 5, "cursor": "abc",
		},
		method: http.MethodGet, path: "/forms/" + testFormID + "/signups",
		wantQuery: map[string]string{
			"email": "ann@example.org", "status": "joined", "from_time": "2026-10-01T00:00:00Z",
			"to_time": "2026-10-31T23:59:59.5+02:00", "limit": "5", "after": "abc",
		},
		resp: page(),
		check: func(t *testing.T, out map[string]any) {
			assert.Equal(t, []any{}, out["signups"], "a page without sign-ups is an empty array")
		},
	}})
}

// A sign-up that is not waiting names its contact and its confirmation, and
// one with single opt-in has neither a confirmation nor an email.
func TestListFormSignupsShowsEachState(t *testing.T) {
	joined := formSignupJSON()
	joined["status"], joined["contact_id"], joined["expires_at"] = "joined", testContactID, nil
	joined["confirmed_at"] = "2026-10-01T10:05:00Z"

	single := formSignupJSON()
	single["status"], single["contact_id"], single["expires_at"] = "joined", testContactID, nil
	single["last_confirmation_email"] = nil

	ended := formSignupJSON()
	ended["status"], ended["contact_id"], ended["expires_at"] = "ended", testContactID, nil
	ended["confirmed_at"] = "2026-10-01T10:05:00Z"

	// The API added the contact, with a key for the sandbox, and the email
	// failed before it had a message.
	added := formSignupJSON()
	added["source"], added["contact_id"], added["page_url"], added["sandbox"] = "api", testContactID, nil, true
	added["last_confirmation_email"] = map[string]any{
		"status": "failed", "reason": "The address is suppressed.", "message_id": nil, "sent_at": nil,
	}

	runToolCases(t, []toolCase{{
		tool: "list_form_signups", args: map[string]any{"form_id": testFormID},
		method: http.MethodGet, path: "/forms/" + testFormID + "/signups", resp: page(joined, single, ended, added),
		check: func(t *testing.T, out map[string]any) {
			for i, status := range []string{"joined", "joined", "ended"} {
				signup := field(t, out, "signups."+strconv.Itoa(i))
				assert.Equal(t, status, field(t, signup, "status"))
				assert.Equal(t, testContactID, field(t, signup, "contact_id"))
				assert.NotContains(t, signup, "expires_at")
			}
			assert.Equal(t, "2026-10-01T10:05:00Z", field(t, out, "signups.0.confirmed_at"))
			assert.NotContains(t, field(t, out, "signups.1"), "confirmed_at")
			assert.NotContains(t, field(t, out, "signups.1"), "last_confirmation_email")

			assert.Equal(t, "api", field(t, out, "signups.3.source"))
			assert.Equal(t, "waiting", field(t, out, "signups.3.status"))
			assert.Equal(t, testContactID, field(t, out, "signups.3.contact_id"))
			assert.Equal(t, true, field(t, out, "signups.3.sandbox"))
			assert.NotContains(t, field(t, out, "signups.3"), "page_url")
			assert.Equal(t, map[string]any{"status": "failed", "reason": "The address is suppressed."},
				field(t, out, "signups.3.last_confirmation_email"))
		},
	}})
}

func TestListConsentRecordsSendsItsFilters(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool: "list_consent_records",
		args: map[string]any{
			"contact_id": " " + testContactID + " ", "list_id": testListID, "form_id": testFormID,
			"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T23:59:59Z",
		},
		method: http.MethodGet, path: "/consent-records",
		wantQuery: map[string]string{
			"contact_id": testContactID, "list_id": testListID, "form_id": testFormID,
			"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T23:59:59Z",
		},
		noQuery: []string{"email"},
		resp:    page(consentRecordJSON()),
	}})
}

// A filter that the agent left without a value or got wrong never becomes a
// read of every item.
func TestFormListsNeverDropAFilter(t *testing.T) {
	refuse := func(t *testing.T, tool string, args map[string]any, want string) {
		t.Helper()
		f := newFakeAPI(t)
		rec := &fakeRecorder{}
		opts := testOptions(t, f)
		opts.Recorder = rec

		text := requireToolError(t, callTool(t, connect(t, opts), tool, args))
		assert.Contains(t, text, want)
		assert.Empty(t, f.calls())
		assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
	}
	ids := []string{"contact_id", "list_id", "form_id"}
	for tool, texts := range map[string][]string{
		"list_consent_records": append([]string{"email"}, ids...),
		"list_form_signups":    {"email", "status"},
	} {
		args := func(name string, value any) map[string]any {
			out := map[string]any{name: value}
			if tool == "list_form_signups" {
				out["form_id"] = testFormID
			}
			return out
		}
		for _, name := range texts {
			for _, value := range []string{"", "  "} {
				t.Run(tool+" "+name+" "+strconv.Quote(value), func(t *testing.T) {
					refuse(t, tool, args(name, value), name+" is empty. Give it a value, or leave "+name+" out to filter by nothing.")
				})
			}
		}
		for _, name := range append([]string{"from_time", "to_time"}, texts...) {
			t.Run(tool+" "+name+" null", func(t *testing.T) {
				f := newFakeAPI(t)
				requireToolError(t, callTool(t, connect(t, testOptions(t, f)), tool, args(name, nil)))
				assert.Empty(t, f.calls())
			})
		}
	}
	for _, name := range ids {
		t.Run(name+" that is no ID", func(t *testing.T) {
			refuse(t, "list_consent_records", map[string]any{name: "ann"}, name+" must be an ID")
		})
		t.Run(name+" of zeros", func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("GET "+apiPath("/consent-records"), http.StatusBadRequest, map[string]any{"message": "invalid " + name})

			text := requireToolError(t, callTool(t, connect(t, testOptions(t, f)), "list_consent_records",
				map[string]any{name: uuid.Nil.String()}))
			assert.Contains(t, text, "invalid "+name)
			assert.Equal(t, uuid.Nil.String(), f.onlyCall(t).Query.Get(name), "the API gets the ID and refuses it")
		})
	}
}

// ownProofRecordJSON is a record of the customer's own proof, sent with an
// add through the API without a page or IP address: it has no form, no
// language and no confirmation email.
func ownProofRecordJSON() map[string]any {
	r := consentRecordJSON()
	r["source"] = "api"
	r["form_id"] = nil
	r["form_name"] = nil
	r["language"] = ""
	r["consent_box"] = false
	r["page_url"] = nil
	r["signup_ip"] = nil
	r["confirmation_email"] = nil
	r["confirmed_ip"] = nil
	return r
}

func TestConsentRecordOfOwnProof(t *testing.T) {
	check := func(t *testing.T, r any) {
		t.Helper()
		assert.Equal(t, "api", field(t, r, "source"))
		assert.Equal(t, testContactID, field(t, r, "contact_id"))
		assert.Equal(t, "Yes, send me the monthly news.", field(t, r, "consent_text"))
		assert.Equal(t, "2026-10-01T10:05:00Z", field(t, r, "confirmed_at"))
		for _, key := range []string{
			"form_id", "form_name", "language", "page_url", "signup_ip", "confirmation_email", "confirmed_ip",
		} {
			assert.NotContains(t, r, key)
		}
	}
	runToolCases(t, []toolCase{
		{
			tool: "list_consent_records", args: map[string]any{},
			method: http.MethodGet, path: "/consent-records", resp: page(ownProofRecordJSON()),
			check: func(t *testing.T, out map[string]any) { check(t, field(t, out, "consent_records.0")) },
		},
		{
			tool: "get_consent_record", args: map[string]any{"consent_record_id": testConsentRecordID},
			method: http.MethodGet, path: "/consent-records/" + testConsentRecordID, resp: ownProofRecordJSON(),
			check: func(t *testing.T, out map[string]any) { check(t, out) },
		},
	})
}

func TestGetFormShowsWhoTurnedSingleOptInOn(t *testing.T) {
	single := formJSON()
	single["opt_in"] = "single"
	single["single_accepted_by"] = "Website key"
	single["single_accepted_at"] = "2026-10-02T09:00:00Z"
	runToolCases(t, []toolCase{{
		tool: "get_form", args: map[string]any{"form_id": testFormID},
		method: http.MethodGet, path: "/forms/" + testFormID, resp: single,
		check: func(t *testing.T, out map[string]any) {
			assert.Equal(t, "single", out["opt_in"])
			assert.Equal(t, "Website key", out["single_accepted_by"])
			assert.Equal(t, "2026-10-02T09:00:00Z", out["single_accepted_at"])
		},
	}})
}

func TestCreateFormSendsEveryPartGiven(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool: "create_form",
		args: map[string]any{
			"name": "Offers", "list_ids": []string{testListID, testList2ID}, "let_choose": true,
			"from":      map[string]any{"email": "news@mail.example.com", "name": "Example News"},
			"page_name": "offers", "language": "de", "opt_in": "single", "after": "redirect",
			"redirect_url": "https://example.com/thanks",
			"content": map[string]any{
				"heading": "Unsere Angebote", "consent": "Ja, schickt mir Angebote.", "consent_box": false,
				"privacy_url": "https://example.com/privacy",
				"fields": []map[string]any{
					{"source": "email", "label": "E-Mail", "required": true},
					{"source": "contact_field", "key": "plan", "type": "select", "options": []string{"free", "pro"}},
				},
				"footer": []map[string]any{{"label": "Impressum", "url": "https://example.com/impressum"}},
			},
			"design": map[string]any{"background": "#000000", "corners": 0, "embed_clear": true},
			"texts":  map[string]any{"email_subject": "Bitte bestätigen"},
		},
		method: http.MethodPost, path: "/forms", status: http.StatusCreated, resp: formJSON(),
		wantBody: map[string]any{
			"name": "Offers", "list_ids": []any{testListID, testList2ID}, "let_choose": true,
			"from":      map[string]any{"email": "news@mail.example.com", "name": "Example News"},
			"page_name": "offers", "language": "de", "opt_in": "single", "after": "redirect",
			"redirect_url": "https://example.com/thanks",
			"content": map[string]any{
				"heading": "Unsere Angebote", "consent": "Ja, schickt mir Angebote.", "consent_box": false,
				"privacy_url": "https://example.com/privacy",
				"fields": []any{
					map[string]any{"source": "email", "label": "E-Mail", "required": true},
					map[string]any{"source": "contact_field", "key": "plan", "type": "select", "options": []any{"free", "pro"}},
				},
				"footer": []any{map[string]any{"label": "Impressum", "url": "https://example.com/impressum"}},
			},
			"design": map[string]any{"background": "#000000", "corners": float64(0), "embed_clear": true},
			"texts":  map[string]any{"email_subject": "Bitte bestätigen"},
		},
	}})
}

// In update_form an empty text empties it, an empty picture removes it, an
// empty array empties it, and an omitted field is not sent.
func TestUpdateFormEmptiesWhatItNamesEmpty(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool: "update_form",
		args: map[string]any{
			"form_id": testFormID, "name": "Offers", "opt_in": "double",
			"from":    map[string]any{"name": ""},
			"content": map[string]any{"overline": "", "footer": []any{}},
			"design":  map[string]any{"image": "", "logo": "https://media.example.com/new.png"},
		},
		method: http.MethodPut, path: "/forms/" + testFormID, resp: formJSON(),
		wantBody: map[string]any{
			"name": "Offers", "opt_in": "double",
			"from":    map[string]any{"name": ""},
			"content": map[string]any{"overline": "", "footer": []any{}},
			"design":  map[string]any{"image": nil, "logo": "https://media.example.com/new.png"},
		},
	}})

	t.Run("new lists replace the form's lists", func(t *testing.T) {
		runToolCases(t, []toolCase{{
			tool: "update_form", args: map[string]any{"form_id": testFormID, "list_ids": []string{testList2ID}},
			method: http.MethodPut, path: "/forms/" + testFormID, resp: formJSON(),
			wantBody: map[string]any{"list_ids": []any{testList2ID}},
		}})
	})
}

// create_form sends each other language with the texts that the call names,
// and one that it names empty as it is.
func TestCreateFormSendsItsLanguagesAndUnsubscribePage(t *testing.T) {
	parts := func() map[string]any {
		return map[string]any{
			"language": "en",
			"translations": map[string]any{
				"de": map[string]any{
					"content": map[string]any{
						"overline": "", "heading": "Unsere Neuigkeiten", "text": "Eine E-Mail im Monat.",
						"button": "Anmelden", "consent": "Ja, schickt mir die Neuigkeiten.", "notes": "Jederzeit abmelden.",
						"fields": map[string]any{
							"email":      map[string]any{"placeholder": ""},
							"field_plan": map[string]any{"label": "Tarif", "placeholder": "Bitte wählen"},
						},
					},
					"texts":            map[string]any{"email_subject": "Bitte bestätigen"},
					"unsubscribe_page": map[string]any{"texts": map[string]any{"heading": "Abmelden?", "note": ""}},
				},
				"fr": map[string]any{},
			},
			"unsubscribe_page": map[string]any{
				"enabled": true, "texts": map[string]any{"overline": "You get {list}", "note": ""},
			},
		}
	}
	args := parts()
	args["name"], args["list_ids"] = "News", []string{testListID}
	args["from"] = map[string]any{"email": "news@mail.example.com"}
	want := parts()
	want["name"], want["list_ids"] = "News", []any{testListID}
	want["from"] = map[string]any{"email": "news@mail.example.com"}

	runToolCases(t, []toolCase{{
		tool: "create_form", args: args, method: http.MethodPost, path: "/forms", status: http.StatusCreated,
		resp: formJSON(), wantBody: want,
	}})
}

func TestCreateFormRefusesANullLanguage(t *testing.T) {
	f := newFakeAPI(t)
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Recorder = rec

	text := requireToolError(t, callTool(t, connect(t, opts), "create_form", map[string]any{
		"name": "News", "list_ids": []string{testListID}, "from": map[string]any{"email": "news@mail.example.com"},
		"translations": map[string]any{"de": nil},
	}))
	assert.Contains(t, text, "translations")
	assert.Empty(t, f.calls())
	assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
}

// In update_form null removes a language and takes a text of an unsubscribe
// page back to that of the default unsubscribe page, an empty text empties
// it, and what the call leaves out is not sent.
func TestUpdateFormKeepsNullApartFromAnOmittedKey(t *testing.T) {
	pageTexts := map[string]any{"heading": nil, "note": "", "done": "See you"}
	tests := map[string]map[string]any{
		"a language that is removed next to one that changes": {
			"translations": map[string]any{
				"fr": nil,
				"de": map[string]any{"content": map[string]any{"heading": "Neu"}},
			},
		},
		"the old default language that is removed": {
			"language": "de", "translations": map[string]any{"en": nil},
		},
		"the texts of the unsubscribe page in the default language": {
			"unsubscribe_page": map[string]any{"texts": pageTexts},
		},
		"the texts of the unsubscribe page in another language": {
			"translations": map[string]any{"de": map[string]any{"unsubscribe_page": map[string]any{"texts": pageTexts}}},
		},
		"the switch of the unsubscribe page alone": {
			"unsubscribe_page": map[string]any{"enabled": false},
		},
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			args := map[string]any{"form_id": testFormID}
			maps.Copy(args, change)
			runToolCases(t, []toolCase{{
				tool: "update_form", args: args, method: http.MethodPut, path: "/forms/" + testFormID,
				resp: formJSON(), wantBody: change,
			}})
		})
	}
}

// The schema that an agent reads allows null where it does something, and for
// a language only in update_form.
func TestFormSchemasAllowNullWhereItActs(t *testing.T) {
	type property struct {
		Type                 any                 `json:"type"`
		Properties           map[string]property `json:"properties"`
		AdditionalProperties json.RawMessage     `json:"additionalProperties"`
	}
	valueOf := func(t *testing.T, p property) property {
		t.Helper()
		var value property
		require.NoError(t, json.Unmarshal(p.AdditionalProperties, &value))
		return value
	}
	res, err := connect(t, testOptions(t, newFakeAPI(t))).ListTools(context.Background(), nil)
	require.NoError(t, err)
	languages := map[string]any{"create_form": "object", "update_form": []any{"null", "object"}}
	seen := 0
	for _, tl := range res.Tools {
		want, ok := languages[tl.Name]
		if !ok {
			continue
		}
		seen++
		t.Run(tl.Name, func(t *testing.T) {
			raw, err := json.Marshal(tl.InputSchema)
			require.NoError(t, err)
			var schema property
			require.NoError(t, json.Unmarshal(raw, &schema))

			language := valueOf(t, schema.Properties["translations"])
			assert.Equal(t, want, language.Type)
			for _, unsubscribePage := range []property{
				schema.Properties["unsubscribe_page"], language.Properties["unsubscribe_page"],
			} {
				assert.Equal(t, []any{"null", "string"}, valueOf(t, unsubscribePage.Properties["texts"]).Type)
			}
			assert.NotContains(t, language.Properties["unsubscribe_page"].Properties, "enabled",
				"the switch is that of the form")
		})
	}
	assert.Equal(t, len(languages), seen)
}

func TestGetFormInOneLanguage(t *testing.T) {
	plain := formJSON()
	plain["translations"] = map[string]any{}
	plain["unsubscribe_page"] = map[string]any{"enabled": false, "texts": map[string]any{}}
	runToolCases(t, []toolCase{{
		tool: "get_form", args: map[string]any{"form_id": testFormID},
		method: http.MethodGet, path: "/forms/" + testFormID, resp: plain,
		check: func(t *testing.T, out map[string]any) {
			assert.NotContains(t, out, "translations")
			assert.Equal(t, map[string]any{"enabled": false}, out["unsubscribe_page"])
		},
	}})
}

func TestFormToolsRefuseAMalformedID(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"get_form":           {map[string]any{"form_id": "news"}, "form_id must be an ID"},
		"publish_form":       {map[string]any{"form_id": " "}, "form_id is required."},
		"list_form_signups":  {map[string]any{"form_id": ""}, "form_id is required."},
		"get_consent_record": {map[string]any{"consent_record_id": "abc"}, "consent_record_id must be an ID"},
		"create_form": {map[string]any{
			"name": "News", "list_ids": []string{"news"}, "from": map[string]any{"email": "news@mail.example.com"},
		}, "list_ids must be an ID"},
		"update_form": {map[string]any{"form_id": testFormID, "list_ids": []string{testListID, "x"}}, "list_ids must be an ID"},
	}
	for tool, tt := range tests {
		t.Run(tool, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, tool, tt.args))
			assert.Contains(t, text, tt.want)
			assert.Empty(t, f.calls())
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestFormToolsKeepTheAPIRefusal(t *testing.T) {
	const (
		paidPlansOnly = "Single opt-in is for paid plans only."
		missingScope  = "insufficient permissions for the required scope"
		planAnswer    = "AhaSend refused the request: Single opt-in is for paid plans only. Use opt_in double, or " +
			"the user can move the account to a paid plan first."
		scopeAnswer = "AhaSend refused the request: insufficient permissions for the required scope. This " +
			"connection's scopes can be changed on the API Keys page of the AhaSend dashboard, or by connecting again."
	)
	createSingle := map[string]any{
		"name": "News", "list_ids": []string{testListID}, "opt_in": " single ",
		"from": map[string]any{"email": "news@mail.example.com"},
	}
	updateSingle := map[string]any{"form_id": testFormID, "opt_in": "single"}
	tests := []struct {
		name, tool, pattern string
		status              int
		message             string
		args                map[string]any
		want                string
	}{
		{
			name: "create_form without a paid plan", tool: "create_form", pattern: "POST " + apiPath("/forms"),
			status: http.StatusForbidden, message: paidPlansOnly, args: createSingle, want: planAnswer,
		},
		{
			name: "update_form without a paid plan", tool: "update_form", pattern: "PUT " + apiPath("/forms/"+testFormID),
			status: http.StatusForbidden, message: paidPlansOnly, args: updateSingle, want: planAnswer,
		},
		{
			name: "create_form without the scope", tool: "create_form", pattern: "POST " + apiPath("/forms"),
			status: http.StatusForbidden, message: missingScope, args: createSingle, want: scopeAnswer,
		},
		{
			name: "update_form without the scope", tool: "update_form", pattern: "PUT " + apiPath("/forms/"+testFormID),
			status: http.StatusForbidden, message: missingScope, args: updateSingle, want: scopeAnswer,
		},
		{
			name: "update_form of the design without the scope", tool: "update_form",
			pattern: "PUT " + apiPath("/forms/"+testFormID), status: http.StatusForbidden, message: missingScope,
			args: map[string]any{"form_id": testFormID, "design": map[string]any{"button": "#ff3300"}},
			want: scopeAnswer,
		},
		{
			name: "turn_off_form of a form a list uses", tool: "turn_off_form",
			pattern: "POST " + apiPath("/forms/"+testFormID+"/turn-off"), status: http.StatusConflict,
			message: "Used by lists: Newsletter. Change those lists first.",
			args:    map[string]any{"form_id": testFormID},
			want:    "AhaSend refused the request (HTTP 409): Used by lists: Newsletter. Change those lists first.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle(tt.pattern, tt.status, map[string]any{"message": tt.message})
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			assert.Equal(t, tt.want, requireToolError(t, callTool(t, cs, tt.tool, tt.args)))
			assert.Equal(t, ErrorKindAPI4xx, rec.only(t).ErrorKind)
		})
	}
}

// create_form and update_form send the name, the opt-in and a new sender's
// address without outer spaces.
func TestFormToolsTrimTheirNamesAndOptIn(t *testing.T) {
	runToolCases(t, []toolCase{
		{
			tool: "create_form",
			args: map[string]any{
				"name": " News ", "list_ids": []string{testListID}, "opt_in": " double ",
				"from": map[string]any{"email": " news@mail.example.com "},
			},
			method: http.MethodPost, path: "/forms", status: http.StatusCreated, resp: formJSON(),
			wantBody: map[string]any{
				"name": "News", "list_ids": []any{testListID}, "opt_in": "double",
				"from": map[string]any{"email": "news@mail.example.com"},
			},
		},
		{
			tool: "update_form",
			args: map[string]any{
				"form_id": testFormID, "name": " Offers ", "opt_in": " double ",
				"from": map[string]any{"email": " offers@mail.example.com "},
			},
			method: http.MethodPut, path: "/forms/" + testFormID, resp: formJSON(),
			wantBody: map[string]any{
				"name": "Offers", "opt_in": "double", "from": map[string]any{"email": "offers@mail.example.com"},
			},
		},
	})
}

func TestCreateFormNeedsTheSenderAddress(t *testing.T) {
	res, err := connect(t, testOptions(t, newFakeAPI(t))).ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tl := range res.Tools {
		if tl.Name != "create_form" {
			continue
		}
		raw, err := json.Marshal(tl.InputSchema)
		require.NoError(t, err)
		var schema struct {
			Required   []string `json:"required"`
			Properties map[string]struct {
				Required []string `json:"required"`
			} `json:"properties"`
		}
		require.NoError(t, json.Unmarshal(raw, &schema))
		assert.ElementsMatch(t, []string{"name", "list_ids", "from"}, schema.Required)
		assert.Equal(t, []string{"email"}, schema.Properties["from"].Required)
		return
	}
	t.Fatal("create_form is not listed")
}

func TestFormToolsNeedTheirScopes(t *testing.T) {
	tests := []struct {
		scope string
		want  []string
	}{
		{"forms:read", []string{"list_forms", "get_form"}},
		{"forms:write", []string{"create_form", "update_form", "publish_form", "turn_on_form", "turn_off_form"}},
		{"forms:delete", []string{"delete_form"}},
	}
	for _, tt := range tests {
		t.Run(tt.scope, func(t *testing.T) {
			assert.ElementsMatch(t, tt.want, listedWith(t, tt.scope))
		})
	}

	t.Run("contacts:read reads consent records", func(t *testing.T) {
		names := listedWith(t, "contacts:read")
		assert.Contains(t, names, "list_consent_records")
		assert.Contains(t, names, "get_consent_record")
		assert.NotContains(t, names, "list_form_signups")
	})

	t.Run("sign-ups need both read scopes", func(t *testing.T) {
		assert.Contains(t, listedWith(t, "forms:read", "contacts:read"), "list_form_signups")
	})
}

func TestFormDescriptionsSayWhatGoesOutside(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{"create_form", "update_form"} {
		assert.Contains(t, descriptions[name], singleOptInNote, name)
	}
	assert.Contains(t, singleOptInNote, "adds most people to the lists at once, without a confirmation email")
	assert.Contains(t, singleOptInNote, "unconfirmed on a list of the form still get one")
	assert.Contains(t, descriptions["publish_form"], "after an automated content check, as a public page")
	assert.Contains(t, descriptions["publish_form"], "The draft goes online at once when nothing that the check reads "+
		"changed since its last pass")
	assert.Contains(t, descriptions["publish_form"], "stays off when the publish fails, can't run its check or ends changed")
	assert.Contains(t, descriptions["update_form"], "the old link then stops working, while embed_code and "+
		"html_code keep working as long as the old domain stays verified in the account; tell the user before "+
		"publishing such a change")
	assert.Contains(t, singleOptInNote, "a form that has single opt-in already keeps its earlier one")
	assert.Contains(t, descriptions["turn_on_form"], "A form that was never published needs publish_form instead.")
	for _, name := range []string{"list_consent_records", "get_consent_record"} {
		assert.Contains(t, descriptions[name], consentStrangerNote, name)
	}
	assert.Contains(t, descriptions["turn_on_form"], "online again, as a public page")
	for _, name := range []string{"publish_form", "turn_on_form"} {
		assert.Contains(t, descriptions[name], formSendsNote, name)
	}
	assert.Contains(t, formSendsNote, "a real one from the form's sender, whatever this connection's sending mode")
	for _, name := range []string{"create_form", "update_form"} {
		assert.Contains(t, descriptions[name], "The texts of the confirmation email can't hold {{, {% or {#", name)
	}
	for _, name := range []string{"get_form", "publish_form"} {
		assert.Contains(t, descriptions[name], formPublishNote, name)
	}
	for _, name := range []string{"update_form", "publish_form", "turn_on_form", "turn_off_form", "delete_form"} {
		assert.Contains(t, descriptions[name], formBusyNote, name)
	}
	for _, name := range toolNames(ToolsetAudience) {
		assert.NotContains(t, descriptions[name], "admin", name)
	}
	assert.Contains(t, descriptions["delete_contact"], "Its consent records stay")
	assert.Contains(t, descriptions["delete_contact"], "deleted on the consent records page of the dashboard, "+
		"or on their own after their kept_until")
	assert.Contains(t, descriptions["get_consent_record"], "or on its own after kept_until")
	assert.Contains(t, descriptions["list_form_signups"], signupStrangerNote)
}

func TestFormDescriptionsSayWhatLanguagesAndNullDo(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{"create_form", "update_form"} {
		assert.Contains(t, descriptions[name], formLanguagesNote, name)
	}
	assert.Contains(t, formLanguagesNote, "a text that it leaves out is that of the account's default unsubscribe page")
	assert.Contains(t, descriptions["create_form"], "The fields left out come from the account's default unsubscribe "+
		"page and from AhaSend's texts in the form's language.")
	assert.Contains(t, descriptions["update_form"], "null removes a language in translations, with its texts, and takes "+
		"a text of an unsubscribe page back to that of the default unsubscribe page; elsewhere null changes nothing.")
	assert.Contains(t, descriptions["update_form"], "A new language becomes the form's default: it is first added when "+
		"the form lacks it, and the texts of the old default language move to translations.")
}
