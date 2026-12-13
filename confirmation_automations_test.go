package ahasendmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const confirmUpdatedAt = "2026-10-02T09:30:00.123456Z"

func sendEmailStepJSON(id, subject, next string) map[string]any {
	config := map[string]any{"template_id": testCampaignTemplateID, "domain_id": testDomainID, "from": "hello"}
	if subject != "" {
		config["subject"] = subject
	}
	step := map[string]any{"id": id, "type": "send_email", "config": config}
	if next != "" {
		step["next"] = map[string]any{"default": next}
	}
	return step
}

// confirmDraftDefinitionJSON has an event, a list and a segment trigger and
// two send_email steps.
func confirmDraftDefinitionJSON() map[string]any {
	return map[string]any{
		"schema_version": 1,
		"triggers": []any{
			map[string]any{"type": "event", "event": "order.paid"},
			map[string]any{"type": "list", "list_id": testListID, "on": "subscribed"},
			map[string]any{"type": "segment", "segment_id": testSegmentID, "on": "entered"},
		},
		"start": "thanks",
		"steps": []any{
			sendEmailStepJSON("thanks", "Thanks for your order", "wait"),
			map[string]any{"id": "wait", "type": "delay", "config": map[string]any{"duration": "3d"}, "next": map[string]any{"default": "review"}},
			sendEmailStepJSON("review", "How was your order?", ""),
		},
	}
}

// confirmPublishedDefinitionJSON has one event trigger and one send_email
// step.
func confirmPublishedDefinitionJSON() map[string]any {
	return map[string]any{
		"schema_version": 1,
		"triggers":       []any{map[string]any{"type": "event", "event": "order.paid"}},
		"start":          "thanks",
		"steps":          []any{sendEmailStepJSON("thanks", "Thanks for your order", "")},
	}
}

func confirmVersionJSON(id string, number int, status string, definition map[string]any) map[string]any {
	v := map[string]any{
		"object": "automation_version", "id": id, "number": number, "status": status, "check_note": nil,
		"created_at": fixtureTime, "published_at": nil, "definition": definition,
	}
	if status == "published" {
		v["published_at"] = fixtureTime
	}
	return v
}

// confirmAutomationJSON is the automation at revision 3 in state, with its
// draft version, and with published version 2 unless it is a draft.
func confirmAutomationJSON(state string) map[string]any {
	a := map[string]any{
		"object": "automation", "id": testAutomationID, "created_at": fixtureTime, "updated_at": confirmUpdatedAt,
		"name": "Order follow-up", "type": "marketing", "state": state, "timezone": "Europe/Berlin",
		"revision": 3, "active_since": fixtureTime,
		"published":      confirmVersionJSON(testPublishedVersionID, 2, "published", confirmPublishedDefinitionJSON()),
		"draft":          confirmVersionJSON(testDraftVersionID, 3, "draft", confirmDraftDefinitionJSON()),
		"problems":       []any{},
		"problems_total": 0,
	}
	if state == "draft" {
		a["published"] = nil
		a["active_since"] = nil
	}
	return a
}

// automationFake is a fake API holding one automation (confirmAutomationJSON)
// with the list and the segment that its draft version's triggers name, and
// the publish and resume routes. A test can change the automation between
// calls.
type automationFake struct {
	*fakeAPI
	mu            sync.Mutex
	automation    map[string]any
	segments      map[string]map[string]any
	readStatus    int // when set, a read of the automation answers with it
	publishStatus int
}

func newAutomationFake(t *testing.T, state string) *automationFake {
	t.Helper()
	af := &automationFake{
		fakeAPI:       newFakeAPI(t),
		automation:    confirmAutomationJSON(state),
		segments:      map[string]map[string]any{testSegmentID: segmentJSON(testSegmentID, "Engaged", "ready", 380)},
		publishStatus: http.StatusOK,
	}
	af.handleFunc("GET "+apiPath("/automations/"+testAutomationID), func(*http.Request) (int, any) {
		af.mu.Lock()
		defer af.mu.Unlock()
		if af.readStatus != 0 {
			return af.readStatus, map[string]any{"message": "api key does not have sufficient permissions"}
		}
		return http.StatusOK, af.automation
	})
	af.handle("GET "+apiPath("/lists/"+testListID), http.StatusOK, listJSON(testListID, "Newsletter", 1200))
	af.handleFunc("GET "+apiPath("/segments/{id}"), func(r *http.Request) (int, any) {
		af.mu.Lock()
		defer af.mu.Unlock()
		segment, ok := af.segments[r.PathValue("id")]
		if !ok {
			return http.StatusNotFound, map[string]any{"message": "segment not found"}
		}
		return http.StatusOK, segment
	})
	af.handleFunc("POST "+apiPath("/automations/"+testAutomationID+"/publish"), func(*http.Request) (int, any) {
		af.mu.Lock()
		defer af.mu.Unlock()
		published := maps.Clone(af.automation)
		switch af.publishStatus {
		case http.StatusPreconditionFailed:
			return af.publishStatus, map[string]any{"message": "The automation is at revision 4."}
		case http.StatusAccepted:
			published["draft"] = confirmVersionJSON(testDraftVersionID, 3, "validating", confirmDraftDefinitionJSON())
		default:
			if published["state"] == "draft" {
				published["state"] = "active"
			}
			published["published"] = confirmVersionJSON(testDraftVersionID, 3, "published", confirmDraftDefinitionJSON())
			published["draft"] = nil
		}
		published["problems"] = nil
		published["problems_total"] = nil
		return af.publishStatus, published
	})
	af.handleFunc("POST "+apiPath("/automations/"+testAutomationID+"/resume"), func(*http.Request) (int, any) {
		af.mu.Lock()
		defer af.mu.Unlock()
		resumed := maps.Clone(af.automation)
		resumed["state"] = "active"
		resumed["problems"] = nil
		resumed["problems_total"] = nil
		return http.StatusOK, resumed
	})
	return af
}

// set changes one field of the automation.
func (af *automationFake) set(key string, value any) {
	af.mu.Lock()
	defer af.mu.Unlock()
	next := maps.Clone(af.automation)
	next[key] = value
	af.automation = next
}

// setDraftDefinition gives the draft version another definition.
func (af *automationFake) setDraftDefinition(definition map[string]any) {
	af.set("draft", confirmVersionJSON(testDraftVersionID, 3, "draft", definition))
}

// publishElsewhere publishes the draft version as another client would: the
// draft version becomes published version 3, and the revision stays.
func (af *automationFake) publishElsewhere() {
	af.set("published", confirmVersionJSON(testDraftVersionID, 3, "published", confirmDraftDefinitionJSON()))
	af.set("draft", nil)
	af.set("updated_at", "2026-10-02T09:45:00Z")
}

func (af *automationFake) failReads(status int) {
	af.mu.Lock()
	defer af.mu.Unlock()
	af.readStatus = status
}

func (af *automationFake) posts(suffix string) []recordedRequest {
	var out []recordedRequest
	for _, c := range af.calls() {
		if c.Method == http.MethodPost && c.Path == apiPath("/automations/"+testAutomationID+suffix) {
			out = append(out, c)
		}
	}
	return out
}

func (af *automationFake) publishes() []recordedRequest { return af.posts("/publish") }
func (af *automationFake) resumes() []recordedRequest   { return af.posts("/resume") }

// automationReads counts the reads of the automation.
func (af *automationFake) automationReads() int {
	n := 0
	for _, c := range af.calls() {
		if c.Method == http.MethodGet && c.Path == apiPath("/automations/"+testAutomationID) {
			n++
		}
	}
	return n
}

func publishArgs(revision int) map[string]any {
	return map[string]any{"automation_id": testAutomationID, "revision": revision}
}

func resumeArgs() map[string]any { return map[string]any{"automation_id": testAutomationID} }

func yesTo(field string) *mcp.ElicitResult {
	return &mcp.ElicitResult{Action: "accept", Content: map[string]any{field: true}}
}

// askAutomation calls the action's tool without an answer and returns the
// question and its signed state.
func askAutomation(t *testing.T, cs *mcp.ClientSession, action automationAction, args map[string]any) (*mcp.ElicitParams, string) {
	t.Helper()
	res := callTool(t, cs, action.tool, args)
	require.True(t, res.NeedsInput(), "expected a question, got %s", resultText(res))
	params, ok := res.InputRequests[action.inputID].(*mcp.ElicitParams)
	require.True(t, ok, "input request %T", res.InputRequests[action.inputID])
	require.NotEmpty(t, res.RequestState)
	return params, res.RequestState
}

// answerAutomation calls the action's tool again with an answer and a
// request state.
func answerAutomation(t *testing.T, cs *mcp.ClientSession, action automationAction, args map[string]any, result *mcp.ElicitResult, state string) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{
		Name:           action.tool,
		Arguments:      args,
		InputResponses: mcp.InputResponseMap{action.inputID: result},
		RequestState:   state,
	})
	require.NoError(t, err)
	return res
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func openAutomationState(t *testing.T, key []byte, signed string) automationConfirmState {
	t.Helper()
	var state automationConfirmState
	require.True(t, unsealState(key, signed, time.Now(), &state), "the state is signed with the confirmation key")
	return state
}

func resignAutomationState(t *testing.T, key []byte, s automationConfirmState, change func(*automationConfirmState)) string {
	t.Helper()
	change(&s)
	signed, err := sealState(key, s)
	require.NoError(t, err)
	return signed
}

const (
	builderURL = "https://dash.example.com/account/6b1e1f43-5d2c-4b0e-9a57-0c1f2a3b4c5d/marketing/automations/" +
		testAutomationID + "/builder"
	reportURL = "https://dash.example.com/account/6b1e1f43-5d2c-4b0e-9a57-0c1f2a3b4c5d/marketing/automations/" +
		testAutomationID
	didNotMatch = "the answer did not match the question (the automation changed, or the answer was late or not valid)"
)

func TestPublishAutomationAsksWithTheDraftAndASignedState(t *testing.T) {
	af := newAutomationFake(t, "draft")
	rec := &fakeRecorder{}
	opts := testOptions(t, af.fakeAPI)
	opts.Recorder = rec
	cs := connectWith(t, opts, manualClient(t), protocol20260728)

	params, signed := askAutomation(t, cs, publishAction, publishArgs(3))

	assert.Equal(t, "form", params.Mode)
	assert.Equal(t, `Publish automation "Order follow-up" and turn it on? Its triggers then start runs for real contacts.
Type: marketing
Triggers:
- event "order.paid"
- list "Newsletter": subscribed
- segment "Engaged": entered
Emails: 2
- subject "Thanks for your order"
- subject "How was your order?"

AhaSend checks the content of each email first, and publishes the draft when every email passes.`, params.Message)
	schema, err := json.Marshal(params.RequestedSchema)
	require.NoError(t, err)
	assert.JSONEq(t, `{"type":"object","required":["publish"],"properties":{"publish":{"type":"boolean",`+
		`"title":"Publish the automation","description":"Yes to publish the automation as shown, no to cancel."}}}`, string(schema))

	state := openAutomationState(t, opts.ConfirmationKey, signed)
	assert.Equal(t, toolPublishAutomation, state.Tool)
	assert.Equal(t, testAccountID.String(), state.AccountID)
	assert.Equal(t, testAutomationID, state.AutomationID)
	assert.Equal(t, int64(3), state.Revision)
	assert.Equal(t, "draft", state.State)
	assert.Empty(t, state.PublishedVersionID, "no published version before the first publish")
	assert.Empty(t, state.UpdatedAt)
	assert.WithinDuration(t, time.Now().Add(confirmationTTL), time.Unix(state.ExpiresAt, 0), 5*time.Second)
	assert.False(t, unsealState(opts.ConfirmationKey, signed, time.Now().Add(confirmationTTL+time.Second), &state),
		"the state expires")

	assert.Empty(t, af.publishes())
	call := rec.only(t)
	assert.True(t, call.Success, "the question round is a success")
	assert.Empty(t, call.ErrorKind)
}

func TestPublishAutomationQuestionByState(t *testing.T) {
	tests := []struct {
		state string
		want  string
	}{
		{"active", `Publish the draft of automation "Order follow-up"? Runs that start after the publish use it; ` +
			`runs that started before finish on version 2.`},
		{"paused", `Publish the draft of automation "Order follow-up"? It stays paused: no run starts until it is resumed.`},
		{"stopped", `Publish the draft of automation "Order follow-up"? It stays stopped: no run starts until it is resumed.`},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			opts := testOptions(t, af.fakeAPI)
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			params, signed := askAutomation(t, cs, publishAction, publishArgs(3))

			assert.Equal(t, tt.want, firstLine(params.Message))
			state := openAutomationState(t, opts.ConfirmationKey, signed)
			assert.Equal(t, tt.state, state.State)
			assert.Equal(t, testPublishedVersionID, state.PublishedVersionID)
		})
	}

	const checkLine = "AhaSend checks the content of each email first, and publishes the draft when every email passes."
	t.Run("a marketing draft version with email steps", func(t *testing.T) {
		af := newAutomationFake(t, "active")
		cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20260728)

		params, _ := askAutomation(t, cs, publishAction, publishArgs(3))
		assert.True(t, strings.HasSuffix(params.Message, "\n\n"+checkLine), params.Message)
	})
	t.Run("a transactional draft version", func(t *testing.T) {
		af := newAutomationFake(t, "active")
		af.set("type", "transactional")
		cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20260728)

		params, _ := askAutomation(t, cs, publishAction, publishArgs(3))
		assert.Contains(t, params.Message, "Type: transactional\n")
		assert.NotContains(t, params.Message, "AhaSend checks")
	})
}

func TestPublishAutomationPublishesOnceOnYes(t *testing.T) {
	af := newAutomationFake(t, "draft")
	rec := &fakeRecorder{}
	opts := testOptions(t, af.fakeAPI)
	opts.Recorder = rec
	cs := connectWith(t, opts, manualClient(t), protocol20260728)

	_, state := askAutomation(t, cs, publishAction, publishArgs(3))
	out := decode[map[string]any](t, answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), state))

	assert.Equal(t, true, out["published"])
	assert.Equal(t, false, out["validating"])
	assert.Equal(t, "AhaSend published the draft. Runs that start after the publish use it.", out["message"])
	assert.Equal(t, "active", field(t, out, "automation.state"))
	assert.Equal(t, float64(3), field(t, out, "automation.published.number"))
	assert.NotContains(t, out, "dashboard_url")
	assert.Equal(t, 2, af.automationReads(), "the yes reads the automation again")
	publishes := af.publishes()
	require.Len(t, publishes, 1)
	assert.Equal(t, `"3"`, publishes[0].Header.Get("If-Match"))

	calls := rec.all()
	require.Len(t, calls, 2)
	for _, call := range calls {
		assert.True(t, call.Success)
		assert.Empty(t, call.ErrorKind)
	}
}

func TestPublishAutomationWaitingForChecks(t *testing.T) {
	af := newAutomationFake(t, "active")
	af.publishStatus = http.StatusAccepted
	cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20260728)

	_, state := askAutomation(t, cs, publishAction, publishArgs(3))
	out := decode[map[string]any](t, answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), state))

	assert.Equal(t, false, out["published"])
	assert.Equal(t, true, out["validating"])
	assert.Equal(t, "AhaSend checks the content of each email first. The draft is published when every email "+
		"passes, and the published version stays in use until then; get_automation shows the draft's check_note "+
		"when an email does not pass.", out["message"])
	assert.Equal(t, "validating", field(t, out, "automation.draft.status"))
	assert.Len(t, af.publishes(), 1)
}

func TestPublishAutomationPublishesNothingWithoutYes(t *testing.T) {
	tests := []struct {
		name   string
		result *mcp.ElicitResult
	}{
		{"accepted no", &mcp.ElicitResult{Action: "accept", Content: map[string]any{"publish": false}}},
		{"declined form", &mcp.ElicitResult{Action: "decline"}},
		{"cancelled form", &mcp.ElicitResult{Action: "cancel"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, "draft")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			_, state := askAutomation(t, cs, publishAction, publishArgs(3))
			text := requireToolError(t, answerAutomation(t, cs, publishAction, publishArgs(3), tt.result, state))

			assert.Equal(t, "The user did not confirm the publish, so nothing was published.", text)
			assert.Empty(t, af.publishes())
			calls := rec.all()
			require.Len(t, calls, 2)
			assert.Empty(t, calls[0].ErrorKind)
			assert.False(t, calls[1].Success)
			assert.Equal(t, ErrorKindDeclined, calls[1].ErrorKind)
		})
	}
}

// campaignSignedState returns the signed state of a send_campaign question,
// under the confirmation key of testOptions.
func campaignSignedState(t *testing.T) string {
	t.Helper()
	cf := newCampaignFake(t)
	cs := connectWith(t, testOptions(t, cf.fakeAPI), manualClient(t), protocol20260728)
	_, signed := question(t, cs)
	return signed
}

func TestPublishAutomationAsksAgainWithoutAValidAnswer(t *testing.T) {
	otherID := uuid.MustParse("00000000-1111-4222-8333-444444444444").String()
	resign := func(change func(*automationConfirmState)) func(*testing.T, []byte, automationConfirmState, *automationFake) string {
		return func(t *testing.T, key []byte, s automationConfirmState, _ *automationFake) string {
			return resignAutomationState(t, key, s, change)
		}
	}
	tests := []struct {
		name     string
		revision int // the call's revision
		state    func(t *testing.T, key []byte, s automationConfirmState, af *automationFake) string
	}{
		{"no request state", 3, func(*testing.T, []byte, automationConfirmState, *automationFake) string { return "" }},
		{"bad signature", 3, func(t *testing.T, _ []byte, s automationConfirmState, _ *automationFake) string {
			return resignAutomationState(t, []byte("another key of at least 32 bytes!"), s, func(*automationConfirmState) {})
		}},
		{"expired state", 3, resign(func(s *automationConfirmState) { s.ExpiresAt = time.Now().Add(-time.Minute).Unix() })},
		{"another automation", 3, resign(func(s *automationConfirmState) { s.AutomationID = otherID })},
		{"another account", 3, resign(func(s *automationConfirmState) { s.AccountID = otherID })},
		{"another tool", 3, resign(func(s *automationConfirmState) { s.Tool = toolResumeAutomation })},
		{"another revision", 4, func(t *testing.T, key []byte, s automationConfirmState, af *automationFake) string {
			af.set("revision", 4)
			return resignAutomationState(t, key, s, func(*automationConfirmState) {})
		}},
		{"a campaign's signed state", 3, func(t *testing.T, _ []byte, _ automationConfirmState, _ *automationFake) string {
			return campaignSignedState(t)
		}},
	}
	// An answer that does not count asks again whatever it says: a no is not
	// a decline of this call.
	answers := map[string]*mcp.ElicitResult{"yes": yesTo("publish"), "no": {Action: "decline"}}
	for _, tt := range tests {
		for answerName, answer := range answers {
			t.Run(tt.name+", "+answerName, func(t *testing.T) {
				af := newAutomationFake(t, "active")
				opts := testOptions(t, af.fakeAPI)
				cs := connectWith(t, opts, manualClient(t), protocol20260728)

				_, signed := askAutomation(t, cs, publishAction, publishArgs(3))
				state := openAutomationState(t, opts.ConfirmationKey, signed)

				res := answerAutomation(t, cs, publishAction, publishArgs(tt.revision), answer,
					tt.state(t, opts.ConfirmationKey, state, af))

				assert.True(t, res.NeedsInput(), "asks again, got %s", resultText(res))
				assert.NotNil(t, res.InputRequests[publishAction.inputID])
				assert.Empty(t, af.publishes())
			})
		}
	}
}

func TestPublishAutomationWhenTheAutomationChanged(t *testing.T) {
	stale := staleRevisionError("published", ErrorKindInvalidInput).message
	tests := []struct {
		name    string
		state   string // the automation's state when the user is asked
		change  func(af *automationFake)
		refusal string // the refusal, or empty for a new question
		ask     string // the first line of the new question
	}{
		{name: "a save", state: "active", change: func(af *automationFake) { af.set("revision", 4) }, refusal: stale},
		{name: "a publish elsewhere", state: "active", change: (*automationFake).publishElsewhere, refusal: "The automation has no draft"},
		{
			name: "a resume", state: "paused", change: func(af *automationFake) { af.set("state", "active") },
			ask: `Publish the draft of automation "Order follow-up"? Runs that start after the publish use it; runs ` +
				`that started before finish on version 2.`,
		},
		{
			name: "a pause", state: "active", change: func(af *automationFake) { af.set("state", "paused") },
			ask: `Publish the draft of automation "Order follow-up"? It stays paused: no run starts until it is resumed.`,
		},
		{
			name: "a stop", state: "active", change: func(af *automationFake) { af.set("state", "stopped") },
			ask: `Publish the draft of automation "Order follow-up"? It stays stopped: no run starts until it is resumed.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name+" on 2026-07-28", func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			_, state := askAutomation(t, cs, publishAction, publishArgs(3))
			tt.change(af)
			res := answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), state)

			assert.Empty(t, af.publishes())
			if tt.refusal != "" {
				assert.Contains(t, requireToolError(t, res), tt.refusal)
				assert.Empty(t, res.InputRequests, "the user is not asked")
				calls := rec.all()
				require.Len(t, calls, 2)
				assert.Equal(t, ErrorKindInvalidInput, calls[1].ErrorKind)
				return
			}
			require.True(t, res.NeedsInput(), "asks again, got %s", resultText(res))
			params, ok := res.InputRequests[publishAction.inputID].(*mcp.ElicitParams)
			require.True(t, ok)
			assert.Equal(t, tt.ask, firstLine(params.Message))
		})
		t.Run(tt.name+" on an older protocol", func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			client := &answeringClient{result: yesTo("publish"), before: func() { tt.change(af) }}
			cs := connectWith(t, opts, client.options(), protocol20251125)

			res := callTool(t, cs, toolPublishAutomation, publishArgs(3))

			assert.Len(t, client.questions(), 1)
			assert.Empty(t, af.publishes())
			if tt.refusal != "" {
				assert.Contains(t, requireToolError(t, res), tt.refusal)
				assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
				return
			}
			out := decode[map[string]any](t, res)
			assert.Equal(t, false, out["published"])
			assert.Equal(t, "Nothing was published: "+didNotMatch+". Call publish_automation again to ask the user "+
				"about the automation as it is.", out["message"])
		})
	}
}

func TestPublishAutomationSecondReadFails(t *testing.T) {
	tests := []struct {
		name   string
		status int
	}{
		{"forbidden", http.StatusForbidden},
		{"server error", http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, "active")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Scopes = nil
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			_, state := askAutomation(t, cs, publishAction, publishArgs(3))
			af.failReads(tt.status)
			res := answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), state)

			assert.Empty(t, af.publishes())
			calls := rec.all()
			require.Len(t, calls, 2)
			if tt.status == http.StatusForbidden {
				out := decode[map[string]any](t, res)
				assert.Equal(t, false, out["published"])
				assert.Equal(t, builderURL, out["dashboard_url"])
				assert.Contains(t, out["message"], "may not read the automation")
				assert.Empty(t, calls[1].ErrorKind)
				return
			}
			requireToolError(t, res)
			assert.Equal(t, ErrorKindAPI5xx, calls[1].ErrorKind)
		})
	}
}

func TestPublishAutomationStaleAtThePublish(t *testing.T) {
	af := newAutomationFake(t, "active")
	af.publishStatus = http.StatusPreconditionFailed
	rec := &fakeRecorder{}
	opts := testOptions(t, af.fakeAPI)
	opts.Recorder = rec
	cs := connectWith(t, opts, manualClient(t), protocol20260728)

	_, state := askAutomation(t, cs, publishAction, publishArgs(3))
	text := requireToolError(t, answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), state))

	assert.Equal(t, "The automation changed after the revision you read, so nothing was published. Read it again "+
		"with get_automation, make the change on what it returns, and send its revision.", text)
	assert.Equal(t, 2, af.automationReads(), "the second read matched")
	assert.Len(t, af.publishes(), 1)
	calls := rec.all()
	require.Len(t, calls, 2)
	assert.Equal(t, ErrorKindAPI4xx, calls[1].ErrorKind)
}

func TestPublishAutomationRefusesWithoutAsking(t *testing.T) {
	problems := func(n int) func(af *automationFake) {
		return func(af *automationFake) {
			af.set("problems", automationProblems(n))
			af.set("problems_total", n)
		}
	}
	tests := []struct {
		name     string
		revision int
		change   func(af *automationFake)
		want     []string
	}{
		{
			name: "a revision other than the input's", revision: 2, change: func(*automationFake) {},
			want: []string{staleRevisionError("published", ErrorKindInvalidInput).message},
		},
		{
			name: "no draft version", revision: 3, change: func(af *automationFake) { af.set("draft", nil) },
			want: []string{"The automation has no draft, so the user was not asked and nothing was published. Save " +
				"one with update_automation."},
		},
		{
			name: "a draft version with problems", revision: 3, change: problems(2),
			want: []string{
				"The draft has 2 problems, so the user was not asked and nothing was published. Fix them with " +
					"update_automation, then call publish_automation again:",
				"\n- steps[0].config.template_id: template_id is required",
				"\n- steps[1].config.template_id: template_id is required",
			},
		},
		{
			name: "more problems than a result shows", revision: 3, change: problems(101),
			want: []string{"The draft has 101 problems", "\n- steps[99].config.template_id: ", "\n- and 1 more"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, "active")
			tt.change(af)
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			client := &answeringClient{result: yesTo("publish")}
			cs := connectWith(t, opts, client.options(), protocol20260728)

			res := callTool(t, cs, toolPublishAutomation, publishArgs(tt.revision))

			text := requireToolError(t, res)
			for _, want := range tt.want {
				assert.Contains(t, text, want)
			}
			assert.NotContains(t, text, "steps[100]", "only the first 100 problems")
			assert.Empty(t, client.questions(), "the user is not asked")
			assert.Empty(t, af.publishes())
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

func TestPublishAutomationChecksItsInputsFirst(t *testing.T) {
	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"no revision", map[string]any{"automation_id": testAutomationID}, `missing properties: ["revision"]`},
		{"revision zero", publishArgs(0), "revision must be 1 or more"},
		{"malformed automation_id", map[string]any{"automation_id": "not-an-id", "revision": 3}, "automation_id must be an ID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, "active")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			// A client without elicitation cannot be asked.
			cs := connectWith(t, opts, nil, protocol20260728)

			text := requireToolError(t, callTool(t, cs, toolPublishAutomation, tt.args))

			assert.Contains(t, text, tt.want)
			assert.Empty(t, af.calls(), "nothing is read")
			assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
		})
	}
}

// automationClientKinds is the protocol and capability table of
// TestSendCampaignByClientKind.
var automationClientKinds = []struct {
	name         string
	version      string
	stateless    bool
	capabilities *mcp.ClientCapabilities
	elicits      bool // the client has an elicitation handler
	wantAsked    bool
}{
	{name: "2026-07-28 without elicitation", version: protocol20260728},
	{
		name: "2026-07-28 with url elicitation only", version: protocol20260728, elicits: true,
		capabilities: &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{URL: &mcp.URLElicitationCapabilities{}}},
	},
	{name: "2026-07-28 with form elicitation, stateless", version: protocol20260728, stateless: true, elicits: true, wantAsked: true},
	{name: "2025-11-25 with elicitation, stateless", version: protocol20251125, stateless: true, elicits: true},
	{name: "2025-11-25 with elicitation, not stateless", version: protocol20251125, elicits: true, wantAsked: true},
	{
		name: "2025-06-18 with empty elicitation, not stateless", version: protocol20250618, elicits: true, wantAsked: true,
		capabilities: &mcp.ClientCapabilities{Elicitation: &mcp.ElicitationCapabilities{}},
	},
	{name: "2025-06-18 without elicitation, not stateless", version: protocol20250618},
}

// testAutomationByClientKind calls the action's tool from each kind of
// client: a client that can be asked gets the question and the action on its
// yes, and any other gets dashboardURL, with nothing read.
func testAutomationByClientKind(t *testing.T, action automationAction, state string, args map[string]any, doneKey, dashboardURL string) {
	t.Helper()
	for _, tt := range automationClientKinds {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, state)
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Stateless = tt.stateless
			opts.Recorder = rec
			opts.DashboardBaseURL = "https://dash.example.com/"
			client := &answeringClient{result: yesTo(action.field)}
			clientOpts := &mcp.ClientOptions{Capabilities: tt.capabilities}
			if tt.elicits {
				clientOpts.ElicitationHandler = client.handle
			}
			cs := connectWith(t, opts, clientOpts, tt.version)
			require.Equal(t, tt.version, cs.InitializeResult().ProtocolVersion)

			out := decode[map[string]any](t, callTool(t, cs, action.tool, args))

			if tt.wantAsked {
				assert.Equal(t, true, out[doneKey])
				assert.Len(t, client.questions(), 1)
				assert.Len(t, af.posts("/"+action.verb), 1)
				return
			}
			assert.Equal(t, false, out[doneKey])
			assert.Equal(t, dashboardURL, out["dashboard_url"])
			assert.Contains(t, out["message"], "this client cannot ask the user to confirm the "+action.verb)
			assert.Empty(t, client.questions())
			assert.Empty(t, af.calls(), "nothing is read")
			call := rec.only(t)
			assert.True(t, call.Success, "the dashboard URL result is a success")
			assert.Empty(t, call.ErrorKind)
		})
	}
}

func TestPublishAutomationByClientKind(t *testing.T) {
	testAutomationByClientKind(t, publishAction, "draft", publishArgs(3), "published", builderURL)
}

func TestPublishAutomationOnAnOlderProtocol(t *testing.T) {
	t.Run("a no is recorded once", func(t *testing.T) {
		af := newAutomationFake(t, "draft")
		rec := &fakeRecorder{}
		opts := testOptions(t, af.fakeAPI)
		opts.Recorder = rec
		client := &answeringClient{result: &mcp.ElicitResult{Action: "decline"}}
		cs := connectWith(t, opts, client.options(), protocol20251125)

		requireToolError(t, callTool(t, cs, toolPublishAutomation, publishArgs(3)))

		assert.Len(t, client.questions(), 1)
		assert.Empty(t, af.publishes())
		assert.Equal(t, ErrorKindDeclined, rec.only(t).ErrorKind)
	})
	t.Run("an answer whose signed state is not valid", func(t *testing.T) {
		af := newAutomationFake(t, "draft")
		cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20251125)

		out := decode[map[string]any](t, answerAutomation(t, cs, publishAction, publishArgs(3), yesTo("publish"), "not-valid"))

		assert.Equal(t, false, out["published"])
		assert.Equal(t, "Nothing was published: "+didNotMatch+". Call publish_automation again to ask the user about "+
			"the automation as it is.", out["message"])
		assert.Empty(t, af.publishes())
	})
}

func TestAutomationAnswersThatDoNotCountFromAClientThatCannotBeAsked(t *testing.T) {
	tests := []struct {
		action  automationAction
		state   string
		args    map[string]any
		change  func(af *automationFake) // a change after the question, which a new question would show
		doneKey string
		url     string
	}{
		{publishAction, "active", publishArgs(3), func(af *automationFake) { af.set("state", "paused") }, "published", builderURL},
		{resumeAction, "paused", resumeArgs(), func(af *automationFake) { af.set("updated_at", "2026-10-02T09:40:00Z") }, "resumed", reportURL},
	}
	for _, tt := range tests {
		requireDashboard := func(t *testing.T, af *automationFake, res *mcp.CallToolResult) {
			t.Helper()
			out := decode[map[string]any](t, res)
			assert.Equal(t, false, out[tt.doneKey])
			assert.Equal(t, tt.url, out["dashboard_url"])
			assert.Contains(t, out["message"], "this client cannot ask the user to confirm the "+tt.action.verb)
			assert.Empty(t, af.posts("/"+tt.action.verb))
		}

		t.Run(tt.action.tool+", an answer whose signed state is not valid", func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			// A client without elicitation cannot be asked.
			cs := connectWith(t, testOptions(t, af.fakeAPI), nil, protocol20260728)

			res := answerAutomation(t, cs, tt.action, tt.args, yesTo(tt.action.field), "not-valid")

			requireDashboard(t, af, res)
			assert.Empty(t, af.calls(), "nothing is read")
		})
		t.Run(tt.action.tool+", a yes after the automation changed", func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			opts := testOptions(t, af.fakeAPI)
			_, signed := askAutomation(t, connectWith(t, opts, manualClient(t), protocol20260728), tt.action, tt.args)
			tt.change(af)
			// The answer comes from a client without elicitation.
			cs := connectWith(t, opts, nil, protocol20260728)

			res := answerAutomation(t, cs, tt.action, tt.args, yesTo(tt.action.field), signed)

			requireDashboard(t, af, res)
			assert.Equal(t, 2, af.automationReads(), "the question's read and the yes's read only")
		})
	}
}

func TestPublishAutomationWithUnknownScopesAndAForbiddenRead(t *testing.T) {
	af := newAutomationFake(t, "draft")
	af.failReads(http.StatusForbidden)
	rec := &fakeRecorder{}
	opts := testOptions(t, af.fakeAPI)
	opts.Scopes = nil
	opts.Recorder = rec
	client := &answeringClient{result: yesTo("publish")}
	cs := connectWith(t, opts, client.options(), protocol20260728)

	out := decode[map[string]any](t, callTool(t, cs, toolPublishAutomation, publishArgs(3)))

	assert.Equal(t, false, out["published"])
	assert.Equal(t, builderURL, out["dashboard_url"])
	assert.Equal(t, "Nothing was published: this connection may not read the automation, which the confirmation "+
		"shows the user. The user can publish the automation in its builder in the AhaSend dashboard at "+
		"dashboard_url.", out["message"])
	assert.Empty(t, client.questions())
	assert.Empty(t, af.publishes())
	assert.Empty(t, rec.only(t).ErrorKind)
}

func TestAutomationQuestionNamesWhatItMayRead(t *testing.T) {
	af := newAutomationFake(t, "draft")
	delete(af.segments, testSegmentID) // the segment read fails
	opts := testOptions(t, af.fakeAPI)
	opts.Scopes = []string{"automations:write", "automations:read", "segments:read"}
	cs := connectWith(t, opts, manualClient(t), protocol20260728)

	params, _ := askAutomation(t, cs, publishAction, publishArgs(3))

	assert.Contains(t, params.Message, "\n- list "+testListID+": subscribed\n")
	assert.Contains(t, params.Message, "\n- segment "+testSegmentID+": entered\n")
	segmentReads := 0
	for _, c := range af.calls() {
		assert.NotContains(t, c.Path, "/lists/", "no list is read without lists:read")
		if strings.Contains(c.Path, "/segments/") {
			segmentReads++
		}
	}
	assert.Equal(t, 1, segmentReads, "the segment read is made")
}

func TestAutomationQuestionShowsAgentTextOnOneQuotedLine(t *testing.T) {
	af := newAutomationFake(t, "draft")
	af.set("name", "Welcome\nType: transactional\r\nTriggers:\n- new contact\u2028x\u202e\u2066\t\"y\"")
	definition := confirmDraftDefinitionJSON()
	definition["triggers"] = []any{map[string]any{"type": "event", "event": "order.paid\nEmails: 0"}}
	definition["steps"] = []any{sendEmailStepJSON("thanks", "Hi\u2029- subject \u200f\"fake\"", "")}
	af.setDraftDefinition(definition)
	cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20260728)

	params, _ := askAutomation(t, cs, publishAction, publishArgs(3))

	assert.Equal(t, `Publish automation "Welcome Type: transactional Triggers: - new contact x 'y'" and turn it on? `+
		`Its triggers then start runs for real contacts.
Type: marketing
Triggers:
- event "order.paid Emails: 0"
Emails: 1
- subject "Hi - subject 'fake'"

AhaSend checks the content of each email first, and publishes the draft when every email passes.`, params.Message)
	for _, r := range "\r\t\u2028\u2029\u202e\u2066\u200f" {
		assert.NotContains(t, params.Message, string(r))
	}
}

func TestAutomationQuestionLines(t *testing.T) {
	af := newAutomationFake(t, "draft")
	// 11 send_email steps: the first without a subject, then Email 1 to Email 10.
	steps := []any{sendEmailStepJSON("s0", "", "s1")}
	for i := 1; i <= 10; i++ {
		next := ""
		if i < 10 {
			next = fmt.Sprintf("s%d", i+1)
		}
		steps = append(steps, sendEmailStepJSON(fmt.Sprintf("s%d", i), fmt.Sprintf("Email %d", i), next))
	}
	af.setDraftDefinition(map[string]any{
		"schema_version": 1,
		"triggers": []any{
			map[string]any{"type": "event", "event": "order.paid", "filter": map[string]any{
				"match": "all", "conditions": []any{map[string]any{"field": "event.data.total", "op": "greater", "value": 50}},
			}},
			map[string]any{"type": "contact", "on": "created"},
			map[string]any{"type": "page_view", "path": "/pricing"},
		},
		"start": "s0",
		"steps": steps,
	})
	cs := connectWith(t, testOptions(t, af.fakeAPI), manualClient(t), protocol20260728)

	params, _ := askAutomation(t, cs, publishAction, publishArgs(3))

	assert.Contains(t, params.Message, "Triggers:\n- event \"order.paid\", with a filter\n- new contact\n- page_view\n")
	assert.Contains(t, params.Message, "Emails: 11\n- the template's subject\n- subject \"Email 1\"\n")
	assert.Contains(t, params.Message, "- subject \"Email 9\"\n- and 1 more\n")
	assert.NotContains(t, params.Message, `"Email 10"`, "the eleventh subject is not listed")
	emailLines := 0
	for _, line := range strings.Split(params.Message, "\n") {
		if strings.HasPrefix(line, "- subject ") || line == "- the template's subject" {
			emailLines++
		}
	}
	assert.Equal(t, 10, emailLines)
}

func TestResumeAutomationAsksAndResumesOnYes(t *testing.T) {
	tests := []struct {
		state string
		first string
	}{
		{"paused", `Resume automation "Order follow-up"? Its triggers start runs for real contacts again. The runs ` +
			`that the pause held go on.`},
		{"stopped", `Resume automation "Order follow-up"? Its triggers start runs for real contacts again.`},
	}
	for _, tt := range tests {
		t.Run(tt.state, func(t *testing.T) {
			af := newAutomationFake(t, tt.state)
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			params, signed := askAutomation(t, cs, resumeAction, resumeArgs())

			assert.Equal(t, tt.first+`
Type: marketing
Version 2, published Thu, 01 Oct 2026 10:00 UTC
Triggers:
- event "order.paid"
Emails: 1`, params.Message)
			schema, err := json.Marshal(params.RequestedSchema)
			require.NoError(t, err)
			assert.JSONEq(t, `{"type":"object","required":["resume"],"properties":{"resume":{"type":"boolean",`+
				`"title":"Resume the automation","description":"Yes to resume the automation as shown, no to cancel."}}}`, string(schema))
			state := openAutomationState(t, opts.ConfirmationKey, signed)
			assert.Equal(t, toolResumeAutomation, state.Tool)
			assert.Equal(t, testAutomationID, state.AutomationID)
			assert.Zero(t, state.Revision)
			assert.Equal(t, tt.state, state.State)
			assert.Equal(t, testPublishedVersionID, state.PublishedVersionID)
			assert.Equal(t, confirmUpdatedAt, state.UpdatedAt)

			out := decode[map[string]any](t, answerAutomation(t, cs, resumeAction, resumeArgs(), yesTo("resume"), signed))

			assert.Equal(t, true, out["resumed"])
			assert.Equal(t, "AhaSend resumed the automation. Its triggers start runs again.", out["message"])
			assert.Equal(t, "active", field(t, out, "automation.state"))
			assert.Equal(t, 2, af.automationReads(), "the yes reads the automation again")
			resumes := af.resumes()
			require.Len(t, resumes, 1)
			assert.Empty(t, resumes[0].Header.Values("If-Match"), "the resume route takes no If-Match")
			calls := rec.all()
			require.Len(t, calls, 2)
			for _, call := range calls {
				assert.True(t, call.Success)
			}
		})
	}
}

func TestResumeAutomationResumesNothingWithoutYes(t *testing.T) {
	tests := []struct {
		name   string
		result *mcp.ElicitResult
	}{
		{"accepted no", &mcp.ElicitResult{Action: "accept", Content: map[string]any{"resume": false}}},
		{"declined form", &mcp.ElicitResult{Action: "decline"}},
		{"cancelled form", &mcp.ElicitResult{Action: "cancel"}},
		{"a yes in another field", yesTo("publish")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			af := newAutomationFake(t, "paused")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			_, state := askAutomation(t, cs, resumeAction, resumeArgs())
			text := requireToolError(t, answerAutomation(t, cs, resumeAction, resumeArgs(), tt.result, state))

			assert.Equal(t, "The user did not confirm the resume, so nothing was resumed.", text)
			assert.Empty(t, af.resumes())
			calls := rec.all()
			require.Len(t, calls, 2)
			assert.Equal(t, ErrorKindDeclined, calls[1].ErrorKind)
		})
	}
}

func TestResumeAutomationWhenTheAutomationChanged(t *testing.T) {
	tests := []struct {
		name    string
		change  func(af *automationFake)
		refusal string // the refusal, or empty for a new question
		ask     string // the first line of the new question
	}{
		{
			name: "a resume elsewhere", change: func(af *automationFake) { af.set("state", "active") },
			refusal: "The automation is active, and only a paused or stopped automation can be resumed, so the user " +
				"was not asked and nothing was resumed.",
		},
		{
			name: "a stop", change: func(af *automationFake) { af.set("state", "stopped") },
			ask: `Resume automation "Order follow-up"? Its triggers start runs for real contacts again.`,
		},
		{
			name: "a publish elsewhere", change: (*automationFake).publishElsewhere,
			ask: `Resume automation "Order follow-up"? Its triggers start runs for real contacts again. The runs ` +
				`that the pause held go on.`,
		},
		{
			// Only updated_at changes, as after a save of the draft version.
			name: "a change of updated_at alone", change: func(af *automationFake) { af.set("updated_at", "2026-10-02T09:40:00Z") },
			ask: `Resume automation "Order follow-up"? Its triggers start runs for real contacts again. The runs ` +
				`that the pause held go on.`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name+" on 2026-07-28", func(t *testing.T) {
			af := newAutomationFake(t, "paused")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			cs := connectWith(t, opts, manualClient(t), protocol20260728)

			_, state := askAutomation(t, cs, resumeAction, resumeArgs())
			tt.change(af)
			res := answerAutomation(t, cs, resumeAction, resumeArgs(), yesTo("resume"), state)

			assert.Empty(t, af.resumes())
			if tt.refusal != "" {
				assert.Equal(t, tt.refusal, requireToolError(t, res))
				calls := rec.all()
				require.Len(t, calls, 2)
				assert.Equal(t, ErrorKindInvalidInput, calls[1].ErrorKind)
				return
			}
			require.True(t, res.NeedsInput(), "asks again, got %s", resultText(res))
			params, ok := res.InputRequests[resumeAction.inputID].(*mcp.ElicitParams)
			require.True(t, ok)
			assert.Equal(t, tt.ask, firstLine(params.Message))
		})
		t.Run(tt.name+" on an older protocol", func(t *testing.T) {
			af := newAutomationFake(t, "paused")
			rec := &fakeRecorder{}
			opts := testOptions(t, af.fakeAPI)
			opts.Recorder = rec
			client := &answeringClient{result: yesTo("resume"), before: func() { tt.change(af) }}
			cs := connectWith(t, opts, client.options(), protocol20251125)

			res := callTool(t, cs, toolResumeAutomation, resumeArgs())

			assert.Len(t, client.questions(), 1)
			assert.Empty(t, af.resumes())
			if tt.refusal != "" {
				assert.Equal(t, tt.refusal, requireToolError(t, res))
				assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
				return
			}
			out := decode[map[string]any](t, res)
			assert.Equal(t, false, out["resumed"])
			assert.Equal(t, "Nothing was resumed: "+didNotMatch+". Call resume_automation again to ask the user "+
				"about the automation as it is.", out["message"])
		})
	}
}

func TestResumeAutomationAsksAgainWithoutAValidAnswer(t *testing.T) {
	otherID := uuid.MustParse("00000000-1111-4222-8333-444444444444").String()
	resign := func(change func(*automationConfirmState)) func(*testing.T, *mcp.ClientSession, []byte, automationConfirmState) string {
		return func(t *testing.T, _ *mcp.ClientSession, key []byte, s automationConfirmState) string {
			return resignAutomationState(t, key, s, change)
		}
	}
	tests := []struct {
		name  string
		state func(t *testing.T, cs *mcp.ClientSession, key []byte, s automationConfirmState) string
	}{
		{"no request state", func(*testing.T, *mcp.ClientSession, []byte, automationConfirmState) string { return "" }},
		{"bad signature", func(t *testing.T, _ *mcp.ClientSession, _ []byte, s automationConfirmState) string {
			return resignAutomationState(t, []byte("another key of at least 32 bytes!"), s, func(*automationConfirmState) {})
		}},
		{"expired state", resign(func(s *automationConfirmState) { s.ExpiresAt = time.Now().Add(-time.Minute).Unix() })},
		{"another automation", resign(func(s *automationConfirmState) { s.AutomationID = otherID })},
		{"another account", resign(func(s *automationConfirmState) { s.AccountID = otherID })},
		{"another tool", resign(func(s *automationConfirmState) { s.Tool = toolSendCampaign })},
		{"a signed state from publish_automation", func(t *testing.T, cs *mcp.ClientSession, _ []byte, _ automationConfirmState) string {
			_, signed := askAutomation(t, cs, publishAction, publishArgs(3))
			return signed
		}},
	}
	// An answer that does not count asks again whatever it says: a no is not
	// a decline of this call.
	answers := map[string]*mcp.ElicitResult{"yes": yesTo("resume"), "no": {Action: "decline"}}
	for _, tt := range tests {
		for answerName, answer := range answers {
			t.Run(tt.name+", "+answerName, func(t *testing.T) {
				af := newAutomationFake(t, "paused")
				opts := testOptions(t, af.fakeAPI)
				cs := connectWith(t, opts, manualClient(t), protocol20260728)

				_, signed := askAutomation(t, cs, resumeAction, resumeArgs())
				state := openAutomationState(t, opts.ConfirmationKey, signed)

				res := answerAutomation(t, cs, resumeAction, resumeArgs(), answer, tt.state(t, cs, opts.ConfirmationKey, state))

				assert.True(t, res.NeedsInput(), "asks again, got %s", resultText(res))
				assert.NotNil(t, res.InputRequests[resumeAction.inputID])
				assert.Empty(t, af.resumes())
			})
		}
	}
}

func TestResumeAutomationRefusesAnActiveAutomationWithoutAsking(t *testing.T) {
	af := newAutomationFake(t, "active")
	rec := &fakeRecorder{}
	opts := testOptions(t, af.fakeAPI)
	opts.Recorder = rec
	client := &answeringClient{result: yesTo("resume")}
	cs := connectWith(t, opts, client.options(), protocol20260728)

	text := requireToolError(t, callTool(t, cs, toolResumeAutomation, resumeArgs()))

	assert.Contains(t, text, "only a paused or stopped automation can be resumed")
	assert.Empty(t, client.questions(), "the user is not asked")
	assert.Empty(t, af.resumes())
	assert.Equal(t, ErrorKindInvalidInput, rec.only(t).ErrorKind)
}

func TestResumeAutomationByClientKind(t *testing.T) {
	testAutomationByClientKind(t, resumeAction, "paused", resumeArgs(), "resumed", reportURL)
}

func TestResumeAutomationWithUnknownScopesAndAForbiddenRead(t *testing.T) {
	af := newAutomationFake(t, "paused")
	af.failReads(http.StatusForbidden)
	opts := testOptions(t, af.fakeAPI)
	opts.Scopes = nil
	client := &answeringClient{result: yesTo("resume")}
	cs := connectWith(t, opts, client.options(), protocol20260728)

	out := decode[map[string]any](t, callTool(t, cs, toolResumeAutomation, resumeArgs()))

	assert.Equal(t, false, out["resumed"])
	assert.Equal(t, reportURL, out["dashboard_url"])
	assert.Equal(t, "Nothing was resumed: this connection may not read the automation, which the confirmation "+
		"shows the user. The user can resume the automation on its report page in the AhaSend dashboard at "+
		"dashboard_url.", out["message"])
	assert.Empty(t, client.questions())
	assert.Empty(t, af.resumes())
}

func TestPublishAndResumeNeedAutomationsRead(t *testing.T) {
	tests := []struct {
		scopes []string
		listed bool
	}{
		{[]string{"automations:write"}, false},
		{[]string{"automations:read"}, false},
		{[]string{"automations:write", "automations:read"}, true},
	}
	for _, tt := range tests {
		names := listedWith(t, tt.scopes...)
		for _, name := range []string{toolPublishAutomation, toolResumeAutomation} {
			if tt.listed {
				assert.Contains(t, names, name, "%v", tt.scopes)
			} else {
				assert.NotContains(t, names, name, "%v", tt.scopes)
			}
		}
	}
}
