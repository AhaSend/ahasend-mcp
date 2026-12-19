package ahasendmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testAutomationID       = "a1b2c3d4-e5f6-4a7b-8c9d-0e1f2a3b4c5d"
	testPublishedVersionID = "b2c3d4e5-f6a7-4b8c-9d0e-1f2a3b4c5d6e"
	testDraftVersionID     = "c3d4e5f6-a7b8-4c9d-8e0f-2a3b4c5d6e7f"
	testEventID            = "d4e5f6a7-b8c9-4d0e-9f1a-3b4c5d6e7f80"
	testDomainID           = "1f2e3d4c-5b6a-4978-8695-a4b3c2d1e0f9"
)

// automationDefinitionJSON is a definition as the API returns it, with the
// four trigger types, an entry with a key, both exit rule types, the eight
// step types, a condition step with a nested group and a campaign_count value,
// a wait_for_event filter with a path value, an update_contact field set to
// null, and a step of a type that the SDK does not know.
func automationDefinitionJSON() map[string]any {
	return map[string]any{
		"schema_version": 1,
		"triggers": []any{
			map[string]any{"type": "event", "event": "order.paid", "filter": map[string]any{
				"match": "all", "conditions": []any{
					map[string]any{"field": "event.data.total", "op": "greater", "value": 50},
				},
			}},
			map[string]any{"type": "list", "list_id": testListID, "on": "subscribed"},
			map[string]any{"type": "segment", "segment_id": testSegmentID, "on": "entered"},
			map[string]any{"type": "contact", "on": "created"},
		},
		"entry": map[string]any{"mode": "every_time", "key": "trigger.data.order_id"},
		"exit_on": []any{
			map[string]any{"type": "event", "event": "order.refunded"},
			map[string]any{"type": "segment", "segment_id": testSegment2ID, "on": "exited"},
		},
		"start": "thanks",
		"steps": []any{
			map[string]any{
				"id": "thanks", "name": "Thank you email", "description": "Thanks the contact for the order.",
				"type": "send_email",
				"config": map[string]any{
					"template_id": testCampaignTemplateID, "domain_id": testDomainID, "from": "hello",
					"from_name": "Example Shop", "reply_to": "help@example.com", "reply_to_name": "Help",
					"subject": "Thanks for order {{ trigger.data.order_id }}", "preview_text": "Your order is on its way",
				},
				"next": map[string]any{"default": "wait", "not_sent": "tag"},
			},
			map[string]any{"id": "wait", "type": "delay", "config": map[string]any{"duration": "3d"}, "next": map[string]any{"default": "check"}},
			map[string]any{
				"id": "check", "type": "condition",
				"config": map[string]any{"match": "any", "conditions": []any{
					map[string]any{"field": "segment", "op": "in", "value": testSegmentID},
					map[string]any{"match": "all", "conditions": []any{
						map[string]any{"field": "campaign_count", "op": "opened_at_least", "value": map[string]any{"count": 3, "since": "90 days ago"}},
						map[string]any{"field": "attributes.vip", "op": "is_true"},
					}},
				}},
				"next": map[string]any{"true": "await", "false": "leave"},
			},
			map[string]any{
				"id": "await", "type": "wait_for_event",
				"config": map[string]any{"event": "order.shipped", "timeout": "7d", "filter": map[string]any{
					"match": "all", "conditions": []any{
						map[string]any{"field": "event.data.order_id", "op": "equal", "value": map[string]any{"path": "trigger.data.order_id"}},
					},
				}},
				"next": map[string]any{"received": "tag", "timeout": "notify"},
			},
			map[string]any{
				"id": "tag", "type": "update_contact",
				"config": map[string]any{"fields": map[string]any{
					"first_name":            "Ann",
					"attributes.last_order": map[string]any{"path": "trigger.data.order_id"},
					"attributes.coupon":     nil,
				}},
				"next": map[string]any{"default": "join"},
			},
			map[string]any{"id": "join", "type": "add_to_list", "config": map[string]any{"list_id": testListID}, "next": map[string]any{"default": "drop"}},
			map[string]any{"id": "drop", "type": "remove_from_list", "config": map[string]any{"list_id": testList2ID}, "next": map[string]any{"default": "notify"}},
			map[string]any{"id": "notify", "type": "webhook", "config": map[string]any{"url": "https://app.example.com/hooks"}, "next": map[string]any{"default": "leave"}},
			map[string]any{"id": "leave", "type": "exit", "config": map[string]any{"reason": "done"}},
		},
	}
}

// automationDefinitionArgs is automationDefinitionJSON as an agent writes it,
// without schema_version.
func automationDefinitionArgs() map[string]any {
	d := automationDefinitionJSON()
	delete(d, "schema_version")
	return d
}

// shortDefinitionArgs is a small definition as an agent writes it.
func shortDefinitionArgs() map[string]any {
	return map[string]any{
		"triggers": []any{map[string]any{"type": "event", "event": "order.paid"}},
		"start":    "leave",
		"steps":    []any{map[string]any{"id": "leave", "type": "exit", "config": map[string]any{"reason": "done"}}},
	}
}

// shortDefinitionBody is shortDefinitionArgs as the API gets it.
func shortDefinitionBody() map[string]any {
	d := shortDefinitionArgs()
	d["schema_version"] = float64(1)
	return d
}

func automationVersionJSON(id string, number int, status string, withDefinition bool) map[string]any {
	v := map[string]any{
		"object": "automation_version", "id": id, "number": number, "status": status, "check_note": nil,
		"created_at": fixtureTime, "published_at": nil,
	}
	if status == "published" {
		v["published_at"] = fixtureTime
	}
	if withDefinition {
		v["definition"] = automationDefinitionJSON()
	}
	return v
}

// automationJSON is an active automation at revision with a published
// version and a draft version, with their definitions when withDefinitions
// is set. problems is nil for an answer without them.
func automationJSON(revision int, withDefinitions bool, problems []any) map[string]any {
	a := map[string]any{
		"object": "automation", "id": testAutomationID, "created_at": fixtureTime, "updated_at": fixtureTime,
		"name": "Order follow-up", "type": "marketing", "state": "active", "timezone": "Europe/Berlin",
		"revision": revision, "active_since": fixtureTime,
		"published":      automationVersionJSON(testPublishedVersionID, 2, "published", withDefinitions),
		"draft":          automationVersionJSON(testDraftVersionID, 3, "draft", withDefinitions),
		"problems":       problems,
		"problems_total": nil,
	}
	if problems != nil {
		a["problems_total"] = len(problems)
	}
	return a
}

func automationProblems(n int) []any {
	problems := []any{}
	for i := range n {
		problems = append(problems, map[string]any{
			"path": fmt.Sprintf("steps[%d].config.template_id", i), "message": "template_id is required",
		})
	}
	return problems
}

// assertJSONEqual compares two values by their JSON.
func assertJSONEqual(t *testing.T, want, got any) {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	require.NoError(t, err)
	gotJSON, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, string(wantJSON), string(gotJSON))
}

func TestAutomationTools(t *testing.T) {
	automation := "/automations/" + testAutomationID

	cases := []toolCase{
		{
			tool: "list_automations", args: map[string]any{"limit": 5, "cursor": "abc"},
			method: http.MethodGet, path: "/automations", wantQuery: map[string]string{"limit": "5", "after": "abc"},
			resp: page(automationJSON(3, false, nil)),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testAutomationID, field(t, out, "automations.0.id"))
				assert.Equal(t, float64(3), field(t, out, "automations.0.revision"))
				assert.Equal(t, float64(2), field(t, out, "automations.0.published.number"))
				assert.Equal(t, "draft", field(t, out, "automations.0.draft.status"))
				assert.Nil(t, field(t, out, "automations.0.published.definition"), "list results hold no definitions")
				assert.Nil(t, field(t, out, "automations.0.draft.definition"), "list results hold no definitions")
				assert.NotContains(t, field(t, out, "automations.0"), "problems")
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_automation", args: map[string]any{"automation_id": testAutomationID},
			method: http.MethodGet, path: automation, resp: automationJSON(3, true, automationProblems(1)),
			check: func(t *testing.T, out map[string]any) {
				assertJSONEqual(t, automationDefinitionJSON(), field(t, out, "published.definition"))
				assertJSONEqual(t, automationDefinitionJSON(), field(t, out, "draft.definition"))
				assert.Equal(t, "steps[0].config.template_id", field(t, out, "problems.0.path"))
				assert.Equal(t, "template_id is required", field(t, out, "problems.0.message"))
				assert.Equal(t, float64(1), out["problems_total"])
				assert.Equal(t, "active", out["state"])
				assert.Equal(t, fixtureTime, out["active_since"])
			},
		},
		{
			tool: "create_automation",
			args: map[string]any{
				"name": "Order follow-up", "type": " marketing ", "timezone": " Europe/Berlin ",
				"definition": automationDefinitionArgs(),
			},
			method: http.MethodPost, path: "/automations", status: http.StatusCreated,
			resp: automationJSON(1, true, []any{}),
			wantBody: map[string]any{
				"name": "Order follow-up", "type": "marketing", "timezone": "Europe/Berlin",
				"definition": jsonValue(t, automationDefinitionJSON()),
			},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(1), out["revision"])
				assert.Equal(t, []any{}, out["problems"])
				assert.Equal(t, float64(0), out["problems_total"])
				assert.Nil(t, field(t, out, "draft.definition"), "a create returns no definitions")
			},
		},
		{
			tool:   "update_automation",
			args:   map[string]any{"automation_id": testAutomationID, "revision": 3, "name": "Order thanks"},
			method: http.MethodPut, path: automation, resp: automationJSON(4, true, []any{}),
			wantBody:   map[string]any{"name": "Order thanks"},
			wantHeader: map[string]string{"If-Match": `"3"`},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(4), out["revision"])
				assert.Nil(t, field(t, out, "published.definition"), "an update returns no definitions")
			},
		},
		{
			tool: "delete_automation", args: map[string]any{"automation_id": testAutomationID},
			method: http.MethodDelete, path: automation, resp: success("automation deleted"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "automation deleted", out["message"]) },
		},
		{
			tool: "pause_automation", args: map[string]any{"automation_id": testAutomationID},
			method: http.MethodPost, path: automation + "/pause", resp: withState(automationJSON(3, true, nil), "paused"),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "paused", out["state"])
				assert.NotContains(t, out, "problems")
				assert.Nil(t, field(t, out, "draft.definition"))
			},
		},
		{
			tool: "stop_automation", args: map[string]any{"automation_id": testAutomationID},
			method: http.MethodPost, path: automation + "/stop", resp: withState(automationJSON(3, true, nil), "stopped"),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "stopped", out["state"]) },
		},
		{
			tool: "cancel_automation_runs", args: map[string]any{"automation_id": testAutomationID},
			method: http.MethodPost, path: automation + "/cancel-runs", status: http.StatusAccepted,
			resp: success("The live runs are being cancelled."),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "The live runs are being cancelled.", out["message"])
			},
		},
		{
			tool:   "list_automation_versions",
			args:   map[string]any{"automation_id": testAutomationID, "limit": 5, "cursor": "abc", "with_definitions": true},
			method: http.MethodGet, path: automation + "/versions", wantQuery: map[string]string{"limit": "5", "after": "abc"},
			resp: page(automationVersionJSON(testDraftVersionID, 3, "draft", true)),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testDraftVersionID, field(t, out, "versions.0.id"))
				assertJSONEqual(t, automationDefinitionJSON(), field(t, out, "versions.0.definition"))
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_automation_stats",
			args: map[string]any{
				"automation_id": testAutomationID, "from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T00:00:00Z",
			},
			method: http.MethodGet, path: automation + "/statistics",
			wantQuery: map[string]string{"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T00:00:00Z"},
			resp: map[string]any{"object": "automation_statistics", "automation_id": testAutomationID, "steps": []any{
				map[string]any{
					"step_id": "thanks", "step_type": "send_email", "entered": 120, "in_step": 4,
					"exits": []any{
						map[string]any{"exit": "default", "outcome": "done", "cause": nil, "event": nil, "count": 110},
						map[string]any{
							"exit": nil, "outcome": "exited", "cause": "exit_rule", "event": "order.cancelled", "count": 4,
						},
						map[string]any{"exit": nil, "outcome": "exited", "cause": "unsubscribed", "event": nil, "count": 1},
						map[string]any{"exit": nil, "outcome": "exited", "cause": nil, "event": nil, "count": 1},
					},
					"messages": map[string]any{
						"reception_count": 116, "delivered_count": 112, "bounced_count": 2, "suppressed_count": 1,
						"complained_count": 1, "unsubscribed_count": 3, "opened_count": 80, "clicked_count": 30,
					},
				},
				map[string]any{
					"step_id": "old", "step_type": nil, "entered": nil, "in_step": nil, "exits": nil, "messages": nil,
				},
				map[string]any{
					"step_id": "wait", "step_type": "delay", "entered": 0, "in_step": 0, "exits": []any{}, "messages": nil,
				},
			}},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testAutomationID, out["automation_id"])
				assert.Equal(t, map[string]any{
					"reception_count": float64(116), "delivered_count": float64(112), "bounced_count": float64(2),
					"suppressed_count": float64(1), "complained_count": float64(1), "unsubscribed_count": float64(3),
					"opened_count": float64(80), "clicked_count": float64(30),
				}, field(t, out, "steps.0.messages"))
				assert.Equal(t, float64(120), field(t, out, "steps.0.entered"))
				assert.Equal(t, "default", field(t, out, "steps.0.exits.0.exit"))
				assert.NotContains(t, field(t, out, "steps.0.exits.1"), "exit", "runs that ended in the step")
				assert.Equal(t, map[string]any{
					"outcome": "exited", "cause": "exit_rule", "event": "order.cancelled", "count": float64(4),
				}, field(t, out, "steps.0.exits.1"))
				assert.Equal(t, map[string]any{"outcome": "exited", "cause": "unsubscribed", "count": float64(1)},
					field(t, out, "steps.0.exits.2"), "a cause without an event")
				assert.Equal(t, map[string]any{"outcome": "exited", "count": float64(1)}, field(t, out, "steps.0.exits.3"),
					"visits from before AhaSend recorded causes have none")
				assert.Equal(t, map[string]any{"exit": "default", "outcome": "done", "count": float64(110)},
					field(t, out, "steps.0.exits.0"), "an outcome but exited has no cause")
				assert.Equal(t, map[string]any{"step_id": "old"}, field(t, out, "steps.1"),
					"a number not read in time is missing, not 0")
				assert.Equal(t, []any{}, field(t, out, "steps.2.exits"), "exits that were read and are none stay []")
				assert.Equal(t, float64(0), field(t, out, "steps.2.in_step"))
				assert.NotContains(t, field(t, out, "steps.2"), "messages", "a step that sends no email")
			},
		},
		{
			tool: "preview_automation",
			args: map[string]any{
				"type": "marketing", "definition": shortDefinitionArgs(), "timezone": "Europe/Berlin",
				"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T00:00:00Z",
			},
			method: http.MethodPost, path: "/automations/preview",
			wantBody: map[string]any{
				"type": "marketing", "definition": shortDefinitionBody(), "timezone": "Europe/Berlin",
				"from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T00:00:00Z",
			},
			resp: map[string]any{
				"object": "automation_preview", "from_time": "2026-10-01T00:00:00Z", "to_time": "2026-10-31T00:00:00Z",
				"triggers": []any{
					map[string]any{"position": 0, "events": 12, "runs": 9},
					map[string]any{"position": 1, "events": nil, "runs": nil},
				},
			},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, float64(12), field(t, out, "triggers.0.events"))
				assert.Equal(t, float64(9), field(t, out, "triggers.0.runs"))
				assert.Equal(t, map[string]any{"position": float64(1)}, field(t, out, "triggers.1"),
					"a count not read in time is missing, not 0")
			},
		},
		{
			tool: "simulate_automation",
			args: map[string]any{
				"type": "transactional", "definition": shortDefinitionArgs(), "email": " Ann@Example.org ",
				"trigger_position": 0, "data": map[string]any{"order_id": "A-1042"},
			},
			method: http.MethodPost, path: "/automations/simulate",
			wantBody: map[string]any{
				"type": "transactional", "definition": shortDefinitionBody(), "email": "ann@example.org",
				"trigger_position": float64(0), "data": map[string]any{"order_id": "A-1042"},
			},
			resp: map[string]any{
				"object": "automation_simulation", "status": "exited", "reason": "done",
				"steps": []any{
					map[string]any{
						"step_id": "thanks", "step_type": "send_email", "entered_at": fixtureTime, "left_at": fixtureTime,
						"exit": "default", "outcome": "done", "cause": nil, "event": nil,
						"detail": map[string]any{"subject": "Thanks"},
					},
					map[string]any{
						"step_id": "leave", "step_type": "exit", "entered_at": fixtureTime, "left_at": fixtureTime,
						"exit": nil, "outcome": "exited", "cause": "exit_step", "event": nil, "detail": nil,
					},
				},
				"data": map[string]any{"trigger": map[string]any{"event": "order.paid"}},
			},
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "exited", out["status"])
				assert.Equal(t, "done", out["reason"])
				assert.Equal(t, "Thanks", field(t, out, "steps.0.detail.subject"))
				assert.NotContains(t, field(t, out, "steps.1"), "detail", "a null detail is missing")
				assert.NotContains(t, field(t, out, "steps.1"), "exit")
				assert.Equal(t, "exit_step", field(t, out, "steps.1.cause"))
				assert.NotContains(t, field(t, out, "steps.1"), "event", "a cause without an event")
				for _, missing := range []string{"cause", "event"} {
					assert.NotContains(t, field(t, out, "steps.0"), missing, "an outcome but exited has no cause")
				}
				assert.Equal(t, "order.paid", field(t, out, "data.trigger.event"))
			},
		},
	}
	// Only update_automation names the revision it saves from.
	for i := range cases {
		if cases[i].wantHeader == nil {
			cases[i].noHeader = []string{"If-Match"}
		}
	}
	runToolCases(t, cases)
}

func withState(a map[string]any, state string) map[string]any {
	a["state"] = state
	return a
}

func TestAutomationDefinitionRoundTrips(t *testing.T) {
	f := newFakeAPI(t)
	automation := apiPath("/automations/" + testAutomationID)
	f.handle("GET "+automation, http.StatusOK, automationJSON(3, true, []any{}))
	f.handle("PUT "+automation, http.StatusOK, automationJSON(4, true, []any{}))
	cs := connect(t, testOptions(t, f))

	got := decode[map[string]any](t, callTool(t, cs, "get_automation", map[string]any{"automation_id": testAutomationID}))
	draft := field(t, got, "draft.definition")
	decode[map[string]any](t, callTool(t, cs, "update_automation", map[string]any{
		"automation_id": testAutomationID, "revision": got["revision"], "definition": draft,
	}))

	calls := f.calls()
	require.Len(t, calls, 2)
	require.Equal(t, http.MethodPut, calls[1].Method)
	assertJSONEqual(t, automationDefinitionJSON(), calls[1].Body["definition"])
}

func TestAutomationDefinitionGetsItsSchemaVersion(t *testing.T) {
	for name, version := range map[string]any{"left out": nil, "zero": 0} {
		t.Run(name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("POST "+apiPath("/automations"), http.StatusCreated, automationJSON(1, true, []any{}))
			cs := connect(t, testOptions(t, f))

			definition := shortDefinitionArgs()
			if version != nil {
				definition["schema_version"] = version
			}
			decode[map[string]any](t, callTool(t, cs, "create_automation", map[string]any{
				"name": "Order follow-up", "type": "marketing", "definition": definition,
			}))

			assert.Equal(t, float64(1), field(t, f.onlyCall(t).Body, "definition.schema_version"))
		})
	}
}

// refusalDefinition is a definition as an agent writes it, whose parts the
// refusal tests change: a delay step, a step under test and an exit step.
func refusalDefinition(step map[string]any) map[string]any {
	if step == nil {
		step = map[string]any{"id": "pause", "type": "delay", "config": map[string]any{"duration": "1h"}, "next": map[string]any{"default": "leave"}}
	}
	return map[string]any{
		"triggers": []any{map[string]any{"type": "event", "event": "order.paid"}},
		"entry":    map[string]any{"mode": "once"},
		"exit_on":  []any{map[string]any{"type": "event", "event": "order.refunded"}},
		"start":    "wait",
		"steps": []any{
			map[string]any{"id": "wait", "type": "delay", "config": map[string]any{"duration": "1d"}, "next": map[string]any{"default": "pause"}},
			step,
			map[string]any{"id": "leave", "type": "exit", "config": map[string]any{"reason": "done"}},
		},
	}
}

// part returns a top-level part of a definition, or an item of a list part.
func part(d map[string]any, key string, i int) map[string]any {
	if i < 0 {
		return d[key].(map[string]any)
	}
	return d[key].([]any)[i].(map[string]any)
}

// conditionStep is a condition step whose group holds conditions.
func conditionStep(conditions ...any) map[string]any {
	return map[string]any{
		"id": "check", "type": "condition", "config": map[string]any{"match": "all", "conditions": conditions},
		"next": map[string]any{"true": "leave"},
	}
}

func TestAutomationDefinitionRefusesWhatTheSDKCannotRead(t *testing.T) {
	const typeSentence = "Each trigger, exit rule and step is an object with a type."
	filter := map[string]any{"match": "all", "conditions": []any{
		map[string]any{"field": "event.data.total", "op": "greater", "value": 50},
	}}

	keyRows := []struct {
		name       string
		definition func() map[string]any
		want       string
	}{
		{"misspelt key of an event trigger", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "triggers", 0)["filtr"] = filter
			return d
		}, "triggers[0].filtr is not a key of an event trigger."},
		{"key of an event trigger in another case", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "triggers", 0)["Filter"] = filter
			return d
		}, "triggers[0].Filter is not a key of an event trigger."},
		{"key of the definition", func() map[string]any {
			d := refusalDefinition(nil)
			d["name"] = "Order follow-up"
			return d
		}, "name is not a key of the definition."},
		{"key of the entry", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "entry", -1)["limit"] = 3
			return d
		}, "entry.limit is not a key of the entry."},
		{"key of an event exit rule", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "exit_on", 0)["filter"] = filter
			return d
		}, "exit_on[0].filter is not a key of an event exit rule."},
		{"key of a delay step", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "steps", 0)["wait"] = "1d"
			return d
		}, "steps[0].wait is not a key of a delay step."},
		{"key of an exit step", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "steps", 2)["next"] = map[string]any{"default": "wait"}
			return d
		}, "steps[2].next is not a key of an exit step."},
		{"key of a delay step's config", func() map[string]any {
			d := refusalDefinition(nil)
			part(d, "steps", 0)["config"].(map[string]any)["minutes"] = 5
			return d
		}, "steps[0].config.minutes is not a key of the config of a delay step."},
		{"key of a condition in a step's group", func() map[string]any {
			return refusalDefinition(conditionStep(
				map[string]any{"field": "email", "op": "is_not_empty"},
				map[string]any{"match": "any", "conditions": []any{
					map[string]any{"field": "first_name", "op": "equal", "vaule": "Ann"},
				}},
			))
		}, "steps[1].config.conditions[1].conditions[0].vaule is not a key of this object."},
	}
	for _, row := range keyRows {
		t.Run(row.name, func(t *testing.T) {
			text := requireRefusedDefinition(t, row.definition())
			assert.Contains(t, text, row.want)
		})
	}

	valueRows := []struct {
		name       string
		definition func() map[string]any
		part       string
	}{
		{"schema_version as a string", func() map[string]any {
			d := refusalDefinition(nil)
			d["schema_version"] = "1"
			return d
		}, "schema_version"},
		{"duration as a number", func() map[string]any {
			return refusalDefinition(map[string]any{"id": "pause", "type": "delay", "config": map[string]any{"duration": 5}})
		}, "steps[1]"},
		{"op as a number", func() map[string]any {
			return refusalDefinition(conditionStep(map[string]any{"field": "email", "op": 5}))
		}, "steps[1]"},
		{"field of a nested group's condition as a number", func() map[string]any {
			return refusalDefinition(conditionStep(map[string]any{"match": "any", "conditions": []any{
				map[string]any{"field": 5, "op": "is_empty"},
			}}))
		}, "steps[1]"},
		{"path value as a number", func() map[string]any {
			return refusalDefinition(map[string]any{
				"id": "tag", "type": "update_contact",
				"config": map[string]any{"fields": map[string]any{"first_name": map[string]any{"path": 5}}},
			})
		}, "steps[1]"},
		{"null condition", func() map[string]any {
			return refusalDefinition(conditionStep(nil))
		}, "steps[1]"},
		{"array value", func() map[string]any {
			return refusalDefinition(conditionStep(map[string]any{"field": "email", "op": "equal", "value": []any{"a"}}))
		}, "steps[1]"},
		{"steps as an object", func() map[string]any {
			d := refusalDefinition(nil)
			d["steps"] = map[string]any{}
			return d
		}, "steps"},
		{"steps in another case with a bad value", func() map[string]any {
			d := refusalDefinition(nil)
			delete(d, "steps")
			d["Steps"] = map[string]any{}
			return d
		}, "definition"},
	}
	for _, row := range valueRows {
		t.Run(row.name, func(t *testing.T) {
			text := requireRefusedDefinition(t, row.definition())
			assert.True(t, strings.HasPrefix(text, row.part+": "), "%q starts with %q", text, row.part+": ")
			assert.NotContains(t, text, typeSentence)
		})
	}

	typeRows := []struct {
		name       string
		definition func() map[string]any
		part       string
	}{
		{"step without a type", func() map[string]any {
			return refusalDefinition(map[string]any{"id": "pause", "config": map[string]any{"duration": "1h"}})
		}, "steps[1]"},
		{"trigger as a string", func() map[string]any {
			d := refusalDefinition(nil)
			d["triggers"] = []any{"event"}
			return d
		}, "triggers[0]"},
	}
	for _, row := range typeRows {
		t.Run(row.name, func(t *testing.T) {
			text := requireRefusedDefinition(t, row.definition())
			assert.True(t, strings.HasPrefix(text, row.part+": "), "%q starts with %q", text, row.part+": ")
			assert.Contains(t, text, typeSentence)
		})
	}
}

// requireRefusedDefinition calls create_automation with definition, checks
// that the tool refused it as invalid input before any API call, and returns
// the refusal.
func requireRefusedDefinition(t *testing.T, definition map[string]any) string {
	t.Helper()
	f := newFakeAPI(t)
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Recorder = rec
	cs := connect(t, opts)

	text := requireToolError(t, callTool(t, cs, "create_automation", map[string]any{
		"name": "Order follow-up", "type": "marketing", "definition": definition,
	}))
	assert.Empty(t, f.calls(), "no API call")
	assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
	return text
}

func TestAutomationDefinitionAllowsEmptyKeys(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("POST "+apiPath("/automations"), http.StatusCreated, automationJSON(1, true, []any{}))
	cs := connect(t, testOptions(t, f))

	definition := refusalDefinition(map[string]any{
		"id": "thanks", "type": "send_email",
		"config": map[string]any{"template_id": testCampaignTemplateID, "subject": "Thanks", "reply_to": ""},
		"next":   map[string]any{},
	})
	part(definition, "steps", 0)["next"] = map[string]any{"default": nil}
	decode[map[string]any](t, callTool(t, cs, "create_automation", map[string]any{
		"name": "Order follow-up", "type": "marketing", "definition": definition,
	}))

	body := f.onlyCall(t).Body
	email := field(t, body, "definition.steps.1").(map[string]any)
	assert.NotContains(t, email, "next", "an empty next is left out")
	assert.NotContains(t, email["config"], "reply_to", "an empty value is left out")
	assert.Equal(t, map[string]any{"default": ""}, field(t, body, "definition.steps.0.next"),
		"a null exit is sent as a next that names no step")
}

func TestUpdateAutomationStaleRevision(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("PUT "+apiPath("/automations/"+testAutomationID), http.StatusPreconditionFailed,
		map[string]any{"message": "The automation is at revision 4."})
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Recorder = rec
	cs := connect(t, opts)

	text := requireToolError(t, callTool(t, cs, "update_automation", map[string]any{
		"automation_id": testAutomationID, "revision": 3, "name": "Order thanks",
	}))
	assert.Equal(t, staleRevisionError("saved", ErrorKindAPI4xx).message, text)
	assert.Equal(t, "The automation changed after the revision you read, so nothing was saved. Read it again "+
		"with get_automation, make the change on what it returns, and send its revision.", text)
	assert.NotContains(t, text, "4", "the text gives no revision")
	assert.Equal(t, ErrorKindAPI4xx, rec.only(t).ErrorKind)
}

func TestUpdateAutomationNeedsARevision(t *testing.T) {
	t.Run("the input schema requires it and sets no minimum", func(t *testing.T) {
		cs := connect(t, testOptions(t, newFakeAPI(t)))
		res, err := cs.ListTools(context.Background(), nil)
		require.NoError(t, err)
		var schema struct {
			Required   []string                  `json:"required"`
			Properties map[string]map[string]any `json:"properties"`
		}
		for _, tl := range res.Tools {
			if tl.Name == "update_automation" {
				raw, err := json.Marshal(tl.InputSchema)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(raw, &schema))
			}
		}
		assert.Contains(t, schema.Required, "revision")
		require.Contains(t, schema.Properties, "revision")
		assert.NotContains(t, schema.Properties["revision"], "minimum")
	})

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			"no revision", map[string]any{"automation_id": testAutomationID, "name": "Order thanks"},
			`missing properties: ["revision"]`,
		},
		{
			"revision zero", map[string]any{"automation_id": testAutomationID, "revision": 0, "name": "Order thanks"},
			"revision must be 1 or more: send the revision of the automation as you read it, from get_automation.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, "update_automation", tt.args))
			assert.Contains(t, text, tt.want)
			assert.Empty(t, f.calls(), "no API call")
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestAutomationProblemsShowTheFirst100(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("GET "+apiPath("/automations/"+testAutomationID), http.StatusOK, automationJSON(3, true, automationProblems(150)))
	cs := connect(t, testOptions(t, f))

	out := decode[map[string]any](t, callTool(t, cs, "get_automation", map[string]any{"automation_id": testAutomationID}))
	assert.Len(t, out["problems"], 100)
	assert.Equal(t, "steps[99].config.template_id", field(t, out, "problems.99.path"))
	assert.Equal(t, float64(150), out["problems_total"])
}

func TestAutomationToolsKeepTheAPIRefusal(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		message string
	}{
		{"fault of structure", http.StatusBadRequest, "steps[2].next.timeout: names no step"},
		{"too many automations", http.StatusConflict, "The account already has 100 automations."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFakeAPI(t)
			f.handle("POST "+apiPath("/automations"), tt.status, map[string]any{"message": tt.message})
			cs := connect(t, testOptions(t, f))

			text := requireToolError(t, callTool(t, cs, "create_automation", map[string]any{
				"name": "Order follow-up", "type": "marketing", "definition": shortDefinitionArgs(),
			}))
			assert.Contains(t, text, fmt.Sprintf("HTTP %d", tt.status))
			assert.Contains(t, text, tt.message)
		})
	}
}

func TestListAutomationVersions(t *testing.T) {
	versions := apiPath("/automations/" + testAutomationID + "/versions")
	answer := page(
		automationVersionJSON(testDraftVersionID, 3, "draft", true),
		automationVersionJSON(testPublishedVersionID, 2, "published", true),
	)

	t.Run("default limit and no definitions", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+versions, http.StatusOK, answer)
		cs := connect(t, testOptions(t, f))

		out := decode[map[string]any](t, callTool(t, cs, "list_automation_versions", map[string]any{"automation_id": testAutomationID}))
		assert.Equal(t, "10", f.onlyCall(t).Query.Get("limit"))
		require.Len(t, out["versions"], 2)
		for _, v := range out["versions"].([]any) {
			assert.NotContains(t, v, "definition")
		}
	})

	t.Run("with definitions", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("GET "+versions, http.StatusOK, answer)
		cs := connect(t, testOptions(t, f))

		out := decode[map[string]any](t, callTool(t, cs, "list_automation_versions", map[string]any{
			"automation_id": testAutomationID, "with_definitions": true,
		}))
		require.Len(t, out["versions"], 2)
		for _, v := range out["versions"].([]any) {
			assertJSONEqual(t, automationDefinitionJSON(), v.(map[string]any)["definition"])
		}
	})

	t.Run("a limit over 20", func(t *testing.T) {
		f := newFakeAPI(t)
		rec := &fakeRecorder{}
		opts := testOptions(t, f)
		opts.Recorder = rec
		cs := connect(t, opts)

		text := requireToolError(t, callTool(t, cs, "list_automation_versions", map[string]any{
			"automation_id": testAutomationID, "limit": 21,
		}))
		assert.Equal(t, "limit must be from 1 to 20.", text)
		assert.Empty(t, f.calls(), "no API call")
		assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
	})
}

func TestSimulateAutomationReadsItsOptionalIDs(t *testing.T) {
	simulation := map[string]any{"object": "automation_simulation", "status": "completed", "reason": nil, "steps": []any{}, "data": nil}

	t.Run("empty IDs send nothing", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("POST "+apiPath("/automations/simulate"), http.StatusOK, simulation)
		cs := connect(t, testOptions(t, f))

		out := decode[map[string]any](t, callTool(t, cs, "simulate_automation", map[string]any{
			"type": "marketing", "definition": shortDefinitionArgs(), "email": "ann@example.org",
			"contact_id": "", "event_id": " ",
		}))
		body := f.onlyCall(t).Body
		assert.NotContains(t, body, "contact_id")
		assert.NotContains(t, body, "event_id")
		assert.NotContains(t, out, "data", "a null data is missing")
	})

	t.Run("IDs are sent", func(t *testing.T) {
		f := newFakeAPI(t)
		f.handle("POST "+apiPath("/automations/simulate"), http.StatusOK, simulation)
		cs := connect(t, testOptions(t, f))

		decode[map[string]any](t, callTool(t, cs, "simulate_automation", map[string]any{
			"type": "marketing", "definition": shortDefinitionArgs(), "contact_id": testContactID, "event_id": testEventID,
		}))
		body := f.onlyCall(t).Body
		assert.Equal(t, testContactID, body["contact_id"])
		assert.Equal(t, testEventID, body["event_id"])
	})

	for _, idField := range []string{"contact_id", "event_id"} {
		t.Run("malformed "+idField, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, "simulate_automation", map[string]any{
				"type": "marketing", "definition": shortDefinitionArgs(), idField: "not-an-id",
			}))
			assert.Contains(t, text, idField+" must be an ID")
			assert.Empty(t, f.calls(), "no API call")
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestSimulateAutomationSlowRead(t *testing.T) {
	f := newFakeAPI(t)
	f.handle("POST "+apiPath("/automations/simulate"), http.StatusServiceUnavailable,
		map[string]any{"message": "The contact's events could not be read in time."})
	rec := &fakeRecorder{}
	opts := testOptions(t, f)
	opts.Client = testClientWithRetries(t, f.srv.URL)
	opts.Recorder = rec
	cs := connect(t, opts)

	text := requireToolError(t, callTool(t, cs, "simulate_automation", map[string]any{
		"type": "marketing", "definition": shortDefinitionArgs(), "email": "ann@example.org",
	}))
	assert.Equal(t, "AhaSend could not read the contact's events in time. Call again in a moment.", text)
	f.onlyCall(t)
	assert.Equal(t, ErrorKindAPI5xx, rec.only(t).ErrorKind)
}

func TestAutomationToolsNeedTheirScopes(t *testing.T) {
	reads := []string{"list_automations", "get_automation", "list_automation_versions", "get_automation_stats"}
	tests := []struct {
		scope string
		want  []string
	}{
		{"automations:read", reads},
		{"automations:write", []string{
			"create_automation", "update_automation", "pause_automation", "stop_automation", "cancel_automation_runs",
			"skip_automation_run_wait", "send_automation_run_event", "cancel_automation_run",
		}},
		{"automations:delete", []string{"delete_automation"}},
	}
	for _, tt := range tests {
		t.Run(tt.scope, func(t *testing.T) {
			opts := testOptions(t, newFakeAPI(t))
			opts.Scopes = []string{tt.scope}
			assert.ElementsMatch(t, tt.want, listedNames(t, connect(t, opts)))
		})
	}

	t.Run("automations:read and contacts:read", func(t *testing.T) {
		opts := testOptions(t, newFakeAPI(t))
		opts.Scopes = []string{"automations:read", "contacts:read"}
		names := listedNames(t, connect(t, opts))
		for _, name := range append(reads, "preview_automation", "simulate_automation") {
			assert.Contains(t, names, name)
		}
	})
}

// toolDescriptions returns each catalogue tool's description.
func toolDescriptions() map[string]string {
	descriptions := map[string]string{}
	for _, tl := range allTools() {
		descriptions[tl.info.Name] = tl.mcpTool(&toolEnv{}).Description
	}
	return descriptions
}

func TestDefinitionToolDescriptionsHoldTheDefinitionNote(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{"create_automation", "update_automation", "preview_automation", "simulate_automation"} {
		assert.Contains(t, descriptions[name], automationDefinitionNote, name)
	}
	assert.Contains(t, automationDefinitionNote, segmentLimitsNote)
	assert.Contains(t, automationDefinitionNote, segmentConditionsNote)
}

func TestDeleteDescriptionsNameAutomations(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{
		"delete_list", "delete_segment", "delete_campaign", "delete_domain", "delete_template",
		"delete_campaign_template", "delete_contact",
	} {
		assert.Contains(t, descriptions[name], "automation", name)
	}
}

func TestRunStartingWritesHoldTheRunsNote(t *testing.T) {
	descriptions := toolDescriptions()
	for _, name := range []string{
		"create_contact", "upsert_contacts", "update_contact", "add_contacts_to_list", "upsert_list_contact",
		"remove_contact_from_list", "create_segment", "update_segment",
	} {
		assert.Contains(t, descriptions[name], automationRunsNote, name)
	}
}

const testRunID = "e5f6a7b8-c9d0-4e1f-8a2b-4c5d6e7f8091"

// automationRunJSON is a sandbox test run that waits on its clock in the step
// wait.
func automationRunJSON() map[string]any {
	return map[string]any{
		"object": "automation_run", "id": testRunID, "automation_id": testAutomationID, "version_id": testDraftVersionID,
		"contact_id": testContactID, "status": "active", "reason": nil, "step_id": "wait", "test": true, "sandbox": true,
		"created_at": fixtureTime, "updated_at": fixtureTime, "entered_step_at": fixtureTime,
		"wake_at": nil, "clock_at": fixtureTime, "clock_wake_at": "2026-10-04T10:00:00Z", "ended_at": nil,
		"trigger": map[string]any{
			"type": "event", "event": "order.paid", "event_id": nil, "occurred_at": fixtureTime,
			"data": map[string]any{"order_id": "A-1042"},
		},
	}
}

func TestRunTools(t *testing.T) {
	automation := "/automations/" + testAutomationID
	run := automation + "/runs/" + testRunID
	runDetail := automationRunJSON()
	runDetail["visits"] = []any{
		map[string]any{
			"step_id": "thanks", "step_type": "send_email", "seq": 0, "entered_at": fixtureTime, "left_at": fixtureTime,
			"clock_at": fixtureTime, "exit": "default", "outcome": "done", "cause": nil, "event": nil,
			"detail": map[string]any{"sandbox": true}, "message_id": outboundMessageID,
		},
		map[string]any{
			"step_id": "wait", "step_type": "delay", "seq": 1, "entered_at": fixtureTime, "left_at": fixtureTime,
			"clock_at": nil, "exit": nil, "outcome": "exited", "cause": "exit_rule", "event": "order.cancelled",
			"detail": nil, "message_id": nil,
		},
	}

	runToolCases(t, []toolCase{
		{
			tool:   "list_automation_runs",
			args:   map[string]any{"automation_id": testAutomationID, "status": "active", "limit": 5, "cursor": "abc"},
			method: http.MethodGet, path: automation + "/runs",
			wantQuery: map[string]string{"status": "active", "limit": "5", "after": "abc"},
			resp:      page(automationRunJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testRunID, field(t, out, "runs.0.id"))
				assert.Equal(t, testContactID, field(t, out, "runs.0.contact_id"))
				assert.Equal(t, true, field(t, out, "runs.0.test"))
				assert.Equal(t, true, field(t, out, "runs.0.sandbox"))
				assert.Equal(t, "2026-10-04T10:00:00Z", field(t, out, "runs.0.clock_wake_at"))
				assert.Equal(t, map[string]any{
					"type": "event", "event": "order.paid", "occurred_at": fixtureTime,
					"data": map[string]any{"order_id": "A-1042"},
				}, field(t, out, "runs.0.trigger"), "a test run's trigger has no event_id")
				for _, missing := range []string{"reason", "wake_at", "ended_at", "visits"} {
					assert.NotContains(t, field(t, out, "runs.0"), missing)
				}
				assert.Equal(t, "next-page", out["next_cursor"])
			},
		},
		{
			tool: "get_automation_run", args: map[string]any{"automation_id": testAutomationID, "run_id": testRunID},
			method: http.MethodGet, path: run, resp: runDetail,
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "wait", out["step_id"])
				assert.Equal(t, outboundMessageID, field(t, out, "visits.0.message_id"))
				assert.Equal(t, true, field(t, out, "visits.0.detail.sandbox"))
				assert.Equal(t, "default", field(t, out, "visits.0.exit"))
				for _, missing := range []string{"detail", "message_id", "exit", "clock_at"} {
					assert.NotContains(t, field(t, out, "visits.1"), missing)
				}
				assert.Equal(t, "exit_rule", field(t, out, "visits.1.cause"))
				assert.Equal(t, "order.cancelled", field(t, out, "visits.1.event"))
				for _, missing := range []string{"cause", "event"} {
					assert.NotContains(t, field(t, out, "visits.0"), missing, "an outcome but exited has no cause")
				}
			},
		},
		{
			tool: "list_contact_automation_runs", args: map[string]any{"contact": " Ann@Example.org "},
			method: http.MethodGet, path: "/contacts/ann@example.org/automation-runs",
			wantQuery: map[string]string{"limit": "20"},
			resp:      page(automationRunJSON()),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testRunID, field(t, out, "runs.0.id"))
			},
		},
		{
			tool:   "start_automation_test_run",
			args:   map[string]any{"automation_id": testAutomationID, "version": "published", "contact_id": testContactID},
			method: http.MethodPost, path: automation + "/test", status: http.StatusCreated,
			wantBody: map[string]any{"version": "published", "contact_id": testContactID},
			resp:     automationRunJSON(),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, testRunID, out["id"])
				assert.Equal(t, "active", out["status"])
			},
		},
		{
			tool:   "skip_automation_run_wait",
			args:   map[string]any{"automation_id": testAutomationID, "run_id": testRunID, "step_id": "wait"},
			method: http.MethodPost, path: run + "/skip-wait",
			wantBody: map[string]any{"step_id": "wait"},
			resp:     success("The run's wait is skipped."),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "The run's wait is skipped.", out["message"])
			},
		},
		{
			tool: "send_automation_run_event",
			args: map[string]any{
				"automation_id": testAutomationID, "run_id": testRunID, "step_id": "await",
				"data": map[string]any{"order_id": "A-1042"},
			},
			method: http.MethodPost, path: run + "/event",
			wantBody: map[string]any{"step_id": "await", "data": map[string]any{"order_id": "A-1042"}},
			resp:     success("The run received the event."),
			check: func(t *testing.T, out map[string]any) {
				assert.Equal(t, "The run received the event.", out["message"])
			},
		},
		{
			tool: "cancel_automation_run", args: map[string]any{"automation_id": testAutomationID, "run_id": testRunID},
			method: http.MethodPost, path: run + "/cancel", resp: success("The run is cancelled."),
			check: func(t *testing.T, out map[string]any) { assert.Equal(t, "The run is cancelled.", out["message"]) },
		},
	})
}

func TestStartAutomationTestRunSendsItsRequest(t *testing.T) {
	runToolCases(t, []toolCase{{
		tool: "start_automation_test_run",
		args: map[string]any{
			"automation_id": testAutomationID, "version": " draft ", "email": " Ann@Example.org ",
			"data": map[string]any{"order_id": "A-1042", "total": 129.5}, "sandbox": true, "trigger_position": 0,
		},
		method: http.MethodPost, path: "/automations/" + testAutomationID + "/test", status: http.StatusCreated,
		wantBody: map[string]any{
			"version": "draft", "email": "ann@example.org", "data": map[string]any{"order_id": "A-1042", "total": 129.5},
			"sandbox": true, "trigger_position": float64(0),
		},
		resp: automationRunJSON(),
	}})
}

func TestRunToolsRefuseMalformedIDs(t *testing.T) {
	tests := []struct {
		tool string
		args map[string]any
		want string
	}{
		{"get_automation_run", map[string]any{"automation_id": testAutomationID, "run_id": "not-an-id"}, "run_id must be an ID"},
		{"cancel_automation_run", map[string]any{"automation_id": "not-an-id", "run_id": testRunID}, "automation_id must be an ID"},
		{"start_automation_test_run", map[string]any{"automation_id": testAutomationID, "version": "draft", "contact_id": "not-an-id"}, "contact_id must be an ID"},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			f := newFakeAPI(t)
			rec := &fakeRecorder{}
			opts := testOptions(t, f)
			opts.Recorder = rec
			cs := connect(t, opts)

			text := requireToolError(t, callTool(t, cs, tt.tool, tt.args))
			assert.Contains(t, text, tt.want)
			assert.Empty(t, f.calls(), "no API call")
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestRunToolsKeepTheAPIRefusal(t *testing.T) {
	const refusal = "The run is not an active test run that waits on its clock at step wait."
	f := newFakeAPI(t)
	f.handle("POST "+apiPath("/automations/"+testAutomationID+"/runs/"+testRunID+"/skip-wait"), http.StatusConflict,
		map[string]any{"message": refusal})
	cs := connect(t, testOptions(t, f))

	text := requireToolError(t, callTool(t, cs, "skip_automation_run_wait", map[string]any{
		"automation_id": testAutomationID, "run_id": testRunID, "step_id": "wait",
	}))
	assert.Contains(t, text, "HTTP 409")
	assert.Contains(t, text, refusal)
}
