package ahasendmcp

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func contactFieldJSON(key, label, typ string) map[string]any {
	return map[string]any{"object": "contact_field", "key": key, "label": label, "type": typ}
}

func TestContactFieldTools(t *testing.T) {
	runToolCases(t, []toolCase{
		{
			tool: "list_contact_fields", args: map[string]any{},
			method: http.MethodGet, path: "/contact-fields",
			resp: map[string]any{"object": "list", "data": []map[string]any{
				contactFieldJSON("plan_tier", "Plan tier", "string"),
				contactFieldJSON("renews_on", "Renews on", "date"),
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "plan_tier", field(t, out, "fields.0.key"))
				assert.Equal(t, "Plan tier", field(t, out, "fields.0.label"))
				assert.Equal(t, "string", field(t, out, "fields.0.type"))
				assert.Equal(t, "date", field(t, out, "fields.1.type"))
				assert.NotContains(t, out, "next_cursor")
			},
		},
		{
			tool:   "create_contact_field",
			args:   map[string]any{"key": " plan_tier ", "type": "string", "label": "Plan tier"},
			method: http.MethodPost, path: "/contact-fields", status: http.StatusCreated,
			resp:     contactFieldJSON("plan_tier", "Plan tier", "string"),
			wantBody: map[string]any{"key": "plan_tier", "type": "string", "label": "Plan tier"},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, map[string]any{"key": "plan_tier", "label": "Plan tier", "type": "string"}, out)
			},
		},
		{
			tool:   "update_contact_field",
			args:   map[string]any{"key": "plan_tier", "label": "Plan level"},
			method: http.MethodPut, path: "/contact-fields/plan_tier",
			resp:     contactFieldJSON("plan_tier", "Plan level", "string"),
			wantBody: map[string]any{"label": "Plan level"},
			check:    func(t *testing.T, out map[string]any) { assert.Equal(t, "Plan level", out["label"]) },
		},
		{
			tool: "delete_contact_field", args: map[string]any{"key": "plan_tier"},
			method: http.MethodDelete, path: "/contact-fields/plan_tier", resp: success("contact field deleted"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "contact field deleted", out["message"]) },
		},
	})

	t.Run("without a label", func(t *testing.T) {
		runToolCases(t, []toolCase{{
			tool: "create_contact_field", args: map[string]any{"key": "vip", "type": "boolean"},
			method: http.MethodPost, path: "/contact-fields", status: http.StatusCreated,
			resp:     contactFieldJSON("vip", "vip", "boolean"),
			wantBody: map[string]any{"key": "vip", "type": "boolean"},
		}})
	})
}

func TestContactFieldToolsRefuseAnEmptyKey(t *testing.T) {
	tests := map[string]struct {
		args map[string]any
		want string
	}{
		"create_contact_field": {map[string]any{"key": " ", "type": "string"}, "key is required: give the new field's key."},
		"update_contact_field": {map[string]any{"key": " ", "label": "Plan"}, "key is required: give the field's key, from list_contact_fields."},
		"delete_contact_field": {map[string]any{"key": " "}, "key is required: give the field's key, from list_contact_fields."},
	}
	for tool, tt := range tests {
		t.Run(tool, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, tool, tt.args))
			assert.Equal(t, tt.want, text)
			assert.Empty(t, f.calls())
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestContactFieldToolsKeepTheAPIRefusal(t *testing.T) {
	const refusal = "Used by automations: Welcome. Change those automations first."
	f := newFakeAPI(t)
	f.handle("DELETE "+apiPath("/contact-fields/plan_tier"), http.StatusConflict, map[string]any{"message": refusal})
	cs := connect(t, testOptions(t, f))

	text := requireToolError(t, callTool(t, cs, "delete_contact_field", map[string]any{"key": "plan_tier"}))
	assert.Contains(t, text, "HTTP 409")
	assert.Contains(t, text, refusal)
}

func TestContactFieldToolsNeedTheirScopes(t *testing.T) {
	tests := []struct {
		scope string
		want  []string
	}{
		{"contact-fields:read", []string{"list_contact_fields"}},
		{"contact-fields:write", []string{"create_contact_field", "update_contact_field"}},
		{"contact-fields:delete", []string{"delete_contact_field"}},
	}
	for _, tt := range tests {
		t.Run(tt.scope, func(t *testing.T) {
			opts := testOptions(t, newFakeAPI(t))
			opts.Scopes = []string{tt.scope}
			assert.ElementsMatch(t, tt.want, listedNames(t, connect(t, opts)))
		})
	}
}

func TestContactFieldNotFoundNamesTheMarketingCause(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("GET "+apiPath("/contact-fields"), http.StatusNotFound, map[string]any{"message": "Not Found"})
	cs := connect(t, testOptions(t, f))

	text := requireToolError(t, callTool(t, cs, "list_contact_fields", map[string]any{}))
	assert.Equal(t, "Not found in this AhaSend account. Contacts, contact fields, lists, segments, sign-up forms, "+
		"consent records, campaigns and campaign templates exist only on accounts with marketing turned on.", text)
}
