package ahasendmcp

import (
	"fmt"
	"maps"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
)

func eventJSON(data any) map[string]any {
	return map[string]any{
		"object": "event", "id": testEventID, "event": "order.paid", "contact_id": testContactID, "source": "api",
		"occurred_at": fixtureTime, "received_at": "2026-10-01T10:00:01Z", "data": data,
	}
}

func eventNameJSON(name string, fields map[string]any, lastEventOn any) map[string]any {
	return map[string]any{"object": "event_name", "name": name, "fields": fields, "last_event_on": lastEventOn}
}

func eventReceiptJSON(dispatched bool) map[string]any {
	return map[string]any{"object": "event_receipt", "id": testEventID, "contact_id": testContactID, "dispatched": dispatched}
}

func TestEventTools(t *testing.T) {
	runToolCases(t, []toolCase{
		{
			tool: "send_event",
			args: map[string]any{
				"event": " order.paid ", "email": "ann@example.org", "data": map[string]any{"order_id": "A-1042"},
				"occurred_at": fixtureTime,
			},
			method: http.MethodPost, path: "/events", status: http.StatusAccepted,
			wantBody: map[string]any{
				"event": "order.paid", "email": "ann@example.org", "data": map[string]any{"order_id": "A-1042"},
				"occurred_at": fixtureTime,
			},
			resp: eventReceiptJSON(true),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, map[string]any{"id": testEventID, "contact_id": testContactID, "dispatched": true}, out)
			},
		},
		{
			tool: "list_events",
			args: map[string]any{
				"email": "ann@example.org", "event": "order.paid", "from_time": "2026-10-01T00:00:00Z",
				"to_time": "2026-10-31T00:00:00Z", "limit": 5, "cursor": "abc",
			},
			method: http.MethodGet, path: "/events",
			wantQuery: map[string]string{
				"email": "ann@example.org", "event": "order.paid", "from_time": "2026-10-01T00:00:00Z",
				"to_time": "2026-10-31T00:00:00Z", "limit": "5", "after": "abc",
			},
			noQuery: []string{"contact_id", "external_id"},
			resp:    page(eventJSON(map[string]any{"order_id": "A-1042"}), eventJSON(nil)),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testEventID, field(t, out, "events.0.id"))
				assert.Equal(t, "order.paid", field(t, out, "events.0.event"))
				assert.Equal(t, testContactID, field(t, out, "events.0.contact_id"))
				assert.Equal(t, "api", field(t, out, "events.0.source"))
				assert.Equal(t, "A-1042", field(t, out, "events.0.data.order_id"))
				assert.NotContains(t, field(t, out, "events.1"), "data", "a null data is missing")
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "list_event_names", args: map[string]any{},
			method: http.MethodGet, path: "/events/names",
			resp: map[string]any{"object": "list", "data": []any{
				eventNameJSON("order.paid", map[string]any{"total": "number", "paid_at": "date"}, "2026-12-08"),
				eventNameJSON("order.refunded", map[string]any{}, nil),
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, map[string]any{
					"name": "order.paid", "fields": map[string]any{"total": "number", "paid_at": "date"},
					"last_event_on": "2026-12-08",
				}, field(t, out, "names.0"))
				assert.Equal(t, map[string]any{"name": "order.refunded"}, field(t, out, "names.1"),
					"no types and no last event are missing")
				assert.NotContains(t, out, "next_cursor")
			},
		},
		{
			tool: "get_event_name", args: map[string]any{"name": "order:created"},
			method: http.MethodGet, path: "/events/names/order:created",
			resp: eventNameJSON("order:created", map[string]any{"total": "number"}, "2026-12-08"),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "order:created", out["name"])
				assert.Equal(t, "number", field(t, out, "fields.total"))
			},
		},
		{
			tool:   "save_event_name",
			args:   map[string]any{"name": "order.paid", "fields": map[string]any{"total": "number"}},
			method: http.MethodPut, path: "/events/names/order.paid",
			wantBody: map[string]any{"fields": map[string]any{"total": "number"}},
			resp:     eventNameJSON("order.paid", map[string]any{"total": "number"}, nil),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, map[string]any{"name": "order.paid", "fields": map[string]any{"total": "number"}}, out)
			},
		},
		{
			tool: "delete_event_name", args: map[string]any{"name": "order.paid"},
			method: http.MethodDelete, path: "/events/names/order.paid", resp: success("event name deleted"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "event name deleted", out["message"]) },
		},
	})

	t.Run("save without fields", func(t *testing.T) {
		runToolCases(t, []toolCase{{
			tool: "save_event_name", args: map[string]any{"name": "order.paid"},
			method: http.MethodPut, path: "/events/names/order.paid",
			wantBody: map[string]any{"fields": map[string]any{}},
			resp:     eventNameJSON("order.paid", map[string]any{}, nil),
		}})
	})
}

func TestEventNameToolsRefuseAnEmptyName(t *testing.T) {
	tests := map[string]map[string]any{
		"get_event_name":    {"name": " "},
		"save_event_name":   {"name": " ", "fields": map[string]any{"total": "number"}},
		"delete_event_name": {"name": ""},
	}
	for tool, args := range tests {
		t.Run(tool, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, tool, args))
			assert.Equal(t, "name is required: give the event name, such as order.created.", text)
			assert.Empty(t, f.calls(), "no API call")
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestSendEventNamesItsContact(t *testing.T) {
	tests := []struct {
		name   string
		args   map[string]any
		want   map[string]any
		absent []string
	}{
		{
			"contact_id as given", map[string]any{"contact_id": testContactID},
			map[string]any{"contact_id": testContactID}, []string{"email", "external_id"},
		},
		{
			"an empty contact_id sends none", map[string]any{"contact_id": "", "email": "ann@example.org"},
			map[string]any{"email": "ann@example.org"}, []string{"contact_id", "external_id"},
		},
		{
			"an email trimmed and lower-cased", map[string]any{"email": " Ann@Example.org "},
			map[string]any{"email": "ann@example.org"}, []string{"contact_id", "external_id"},
		},
		{
			"email with external_id", map[string]any{"email": "ann@example.org", "external_id": "crm-1042"},
			map[string]any{"email": "ann@example.org", "external_id": "crm-1042"}, []string{"contact_id"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("POST "+apiPath("/events"), http.StatusAccepted, eventReceiptJSON(true))
			cs := connect(t, testOptions(t, f))

			args := map[string]any{"event": "order.paid"}
			maps.Copy(args, tt.args)
			decode[map[string]any](t, callTool(t, cs, "send_event", args))

			body := f.onlyCall(t).Body
			for k, v := range tt.want {
				assert.Equal(t, v, body[k], k)
			}
			for _, k := range tt.absent {
				assert.NotContains(t, body, k)
			}
		})
	}

	t.Run("a malformed contact_id", func(t *testing.T) {
		f := newFakeAPI(t)
		rec := &fakeRecorder{}
		opts := testOptions(t, f)
		opts.Recorder = rec
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "send_event", map[string]any{"event": "order.paid", "contact_id": "not-an-id"}))
		assert.Contains(t, text, "contact_id must be an ID")
		assert.Empty(t, f.calls(), "no API call")
		assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
	})
}

func TestSendEventNotDispatched(t *testing.T) {
	for _, dispatched := range []bool{false, true} {
		t.Run(fmt.Sprintf("dispatched %t", dispatched), func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("POST "+apiPath("/events"), http.StatusAccepted, eventReceiptJSON(dispatched))
			cs := connect(t, testOptions(t, f))

			out := decode[map[string]any](t, callTool(t, cs, "send_event", map[string]any{
				"event": "order.paid", "email": "ann@example.org", "occurred_at": "2026-09-01T10:00:00Z",
			}))
			assert.Equal(t, dispatched, out["dispatched"])
			if dispatched {
				assert.NotContains(t, out, "message")
				return
			}
			assert.Equal(t, "AhaSend stored the event and started, woke and ended no run, because it happened "+
				"more than 72 hours ago.", out["message"])
		})
	}
}

func TestListEventsSlowRead(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("GET "+apiPath("/events"), http.StatusServiceUnavailable, map[string]any{
		"message": "The events could not be read within 15 seconds. Narrow the time window with from_time and " +
			"to_time, and try again.",
	})
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Client = testClientWithRetries(t, f.srv.URL)
	opts.Recorder = rec
	cs := connect(t, opts)

	text := requireToolError(t, callTool(t, cs, "list_events", map[string]any{"event": "order.paid"}))
	assert.Equal(t, "AhaSend could not read the events in time. Narrow from_time and to_time, and call again.", text)
	f.onlyCall(t)
	assert.Equal(t, ErrorKindAPI5xx, rec.only(t).ErrorKind)
}

func TestEventAndRunToolsNeedTheirScopes(t *testing.T) {
	t.Run("events:send", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"send_event"}, listedWith(t, "events:send"))
	})
	t.Run("events:read", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"list_event_names", "get_event_name"}, listedWith(t, "events:read"))
		assert.Contains(t, listedWith(t, "events:read", "contacts:read"), "list_events")
	})
	t.Run("events:write", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"save_event_name"}, listedWith(t, "events:write"))
	})
	t.Run("events:delete", func(t *testing.T) {
		assert.ElementsMatch(t, []string{"delete_event_name"}, listedWith(t, "events:delete"))
	})
	t.Run("a test run needs contacts:read", func(t *testing.T) {
		assert.NotContains(t, listedWith(t, "automations:write"), "start_automation_test_run")
		assert.Contains(t, listedWith(t, "automations:write", "contacts:read"), "start_automation_test_run")
	})
	t.Run("the run reads need automations:read and contacts:read", func(t *testing.T) {
		reads := []string{"list_automation_runs", "get_automation_run", "list_contact_automation_runs"}
		withoutContacts := listedWith(t, "automations:read")
		withoutAutomations := listedWith(t, "contacts:read")
		both := listedWith(t, "automations:read", "contacts:read")
		for _, name := range reads {
			assert.NotContains(t, withoutContacts, name)
			assert.NotContains(t, withoutAutomations, name)
			assert.Contains(t, both, name)
		}
	})
}

func TestEventNotFoundNamesTheAutomationsCause(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("GET "+apiPath("/events/names"), http.StatusNotFound, map[string]any{"message": "Not Found"})
	f.handle("GET "+apiPath("/events"), http.StatusNotFound, map[string]any{"message": ""})
	cs := connect(t, testOptions(t, f))

	tests := []struct {
		tool string
		args map[string]any
	}{
		{"list_event_names", map[string]any{}},
		// list_events also needs contacts:read, and still gets the automations note.
		{"list_events", map[string]any{"event": "order.paid"}},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			text := requireToolError(t, callTool(t, cs, tt.tool, tt.args))
			assert.Equal(t, "Not found in this AhaSend account. Automations and events exist only on accounts where "+
				"AhaSend has turned them on.", text)
		})
	}
}
