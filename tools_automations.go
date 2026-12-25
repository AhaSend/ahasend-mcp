package ahasendmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/AhaSend/ahasend-go/api"
	"github.com/AhaSend/ahasend-go/models/common"
	"github.com/AhaSend/ahasend-go/models/requests"
	"github.com/AhaSend/ahasend-go/models/responses"
	"github.com/google/uuid"
)

// automationDefinitionNote says how to write an automation definition. Each
// tool that takes a definition holds it.
const automationDefinitionNote = "A definition is a JSON object in the API's form, the form get_automation " +
	"returns: schema_version (1; the tool sets it when it is left out), triggers (up to 5), entry, exit_on (up to " +
	"5), start (a step ID) and steps (up to 100); get_automation shows a complete one. Triggers: " +
	`{"type":"event","event":…,"filter":…}, with conditions on event.data.<path>; ` +
	`{"type":"list","list_id":…,"on":"subscribed"|"unsubscribed"|"removed"}; ` +
	`{"type":"segment","segment_id":…,"on":"entered"|"exited"}; {"type":"contact","on":"created"}. The first ` +
	"trigger that matches starts the run. entry: mode once, every_time or after (with duration), and key, " +
	"trigger.event_id or a path under trigger.data, for one run per key. exit_on: " +
	`{"type":"event","event":…} or {"type":"segment","segment_id":…,"on":…}; it ends the contact's live runs as ` +
	"exited. A step: id (1 to 64 of a-z, 0-9, _ and -, unique), name (optional), description (optional), type, " +
	"config, and next, which maps each exit to the next step's ID. An exit with no next step ends the run as " +
	"completed, except not_sent of send_email, which ends it as exited; to end the line at an exit, leave that " +
	"exit out of next rather than give it null. Steps cannot form a loop. The types, their config and their " +
	"exits: send_email: template_id (a campaign template in a marketing automation, from " +
	"list_campaign_templates; a transactional template in a transactional one, from list_templates), domain_id " +
	"(a verified domain, from list_domains), from (the part before the @), from_name, reply_to, reply_to_name, " +
	"subject, preview_text (subject and preview_text needed in marketing); exits default and not_sent. An email " +
	"gets the contact's data, as a campaign email does, and the run data, such as {{ trigger.data.order_id }}. " +
	"delay: duration; exit default. condition: match and conditions; exits true and false. wait_for_event: " +
	"event, timeout, filter; exits received and timeout. update_contact: fields: first_name and last_name take a " +
	"text, and attributes.<key> a value of the field's type, or null to clear it; any of them can instead take " +
	`{"path": "<run-data path>"}; exit default. add_to_list, remove_from_list: list_id; exit default. exit: ` +
	"reason; no exits. A duration is a whole number and m, h, d or w, such as 15m or 3d, from 1 minute to 365 " +
	"days. Conditions: a group {match, conditions} holds conditions and groups, and a group inside a group holds " +
	"conditions only. A group has the limits of a segment definition: " + segmentLimitsNote + ". A condition " +
	"{field, op, value} reads a contact field, with the fields and operators below; segment, with in or not_in " +
	"and a segment ID; a run-data path: trigger.type, trigger.event, trigger.event_id, trigger.occurred_at, " +
	"trigger.data.<path> or events.<step_id>.<path>; or event.data.<path> in a filter. " + segmentConditionsNote +
	" A run-data or event-data condition takes the operators of its value's JSON type; is_true, is_false, " +
	`is_null and is_not_null take no value. In a wait_for_event filter a value can be {"path": …}. Relative ` +
	"times are read in the automation's timezone. The tool refuses before the API an unknown key, named by its " +
	"path, and a value of the wrong JSON type or a trigger, exit rule or step that is not an object with a " +
	"string type, named by its part, such as steps[1], or by definition when no single part fails. The API " +
	"refuses the other faults of structure (an unknown type, a bad step ID, a start or next that names no step, " +
	"a loop, too many triggers, exit rules or steps) and names each by its path. create_automation and " +
	"update_automation save anything else as the draft version, unfinished or not, and problems names what a " +
	"publish refuses."

// automationRevisionNote says how a save names the revision it was made
// from. get_automation, create_automation and update_automation hold it.
const automationRevisionNote = "An automation has a revision: each update_automation raises it by one and its " +
	"result gives the new one; a publish, pause, resume or stop leaves it. update_automation and " +
	"publish_automation take the revision as you read it, from get_automation, list_automations, or the result " +
	"of create_automation or update_automation, and change nothing when a save came after that read; read it " +
	"again with get_automation then."

// automationProblemsNote says what a draft version's problems are. Each tool
// that returns them holds it.
const automationProblemsNote = "A draft version is saved unfinished, and problems names what a publish " +
	"refuses: the first 100, each with its place in the definition as a path, such as " +
	"steps[2].config.template_id, and problems_total counts them all. publish_automation and " +
	"start_automation_test_run refuse a draft version with any problem, and simulate_automation a definition " +
	"with any; fix them with update_automation and read the problems of its result again."

// maxAutomationProblems is how many of a draft version's problems a result
// shows.
const maxAutomationProblems = 100

// Automation version paging limits. The API's own limit is 20.
const (
	defaultAutomationVersionsLimit = 10
	maxAutomationVersionsLimit     = 20
)

func automationsTools() []tool {
	return []tool{
		newTool(ToolInfo{
			Name:           "list_automations",
			Title:          "List automations",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read"},
			Annotations:    annRead(),
		}, "Lists the automations of this account, newest first, each with its state, revision and the summaries "+
			"of its published and draft versions, but without their definitions; get_automation returns one with "+
			"its definitions. An automation runs a series of steps for one contact at a time, started by its "+
			"triggers. Use it to find an automation. The result holds one page and a next_cursor for the page "+
			"after it.",
			listAutomations),
		newTool(ToolInfo{
			Name:           "get_automation",
			Title:          "Get automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read"},
			Annotations:    annRead(),
		}, "Returns one automation with its state, revision and time zone, its published version and its draft "+
			"version, each with its definition, and the draft version's problems, checked against the account's "+
			"lists, campaigns and contact fields as they are now. Read it before update_automation and "+
			"publish_automation. "+automationRevisionNote+" "+automationProblemsNote,
			getAutomation),
		newTool(ToolInfo{
			Name:           "create_automation",
			Title:          "Create automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annWrite(),
		}, "Creates an automation in the state draft, with its first draft version when a definition is given. "+
			"Its triggers start no run until publish_automation turns it on. Use it to build a new automation. An "+
			"account has at most 100 automations. "+automationRevisionNote+" "+automationProblemsNote+" "+
			automationDefinitionNote+" The result is the new automation without definitions, with its revision "+
			"and the draft version's problems.",
			createAutomation),
		newTool(ToolInfo{
			Name:           "update_automation",
			Title:          "Update automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annWrite(),
		}, "Changes an automation; only the fields given change. A definition goes to the draft version, which "+
			"it replaces, or makes when the automation has none; the published version does not change until "+
			"publish_automation. A new name applies at once, and so does a new time zone, also to the steps that "+
			"live runs still have to do. type changes only before the first publish. A draft version that waits "+
			"for its content checks (validating) becomes draft again. A 409 that says the automation is being "+
			"changed means call again in a moment. "+automationRevisionNote+" "+automationProblemsNote+" "+
			automationDefinitionNote+" The result is the changed automation without definitions, with its new "+
			"revision and the draft version's problems.",
			updateAutomation),
		newTool(ToolInfo{
			Name:           "delete_automation",
			Title:          "Delete automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:delete"},
			Annotations:    annDestructive(),
		}, "Deletes an automation. An automation with live runs, test runs among them, cannot be deleted: end "+
			"them first with cancel_automation_runs. Use it only when the user asks to remove the automation. The "+
			"result is AhaSend's confirmation.",
			deleteAutomation),
		publishAutomationTool(),
		newTool(ToolInfo{
			Name:           "pause_automation",
			Title:          "Pause automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annDestructive(),
		}, "Pauses an active or stopped automation: no run starts, and live runs hold in their step until "+
			"resume_automation. An event while it is paused never starts a run, also after a resume. Use it only "+
			"when the user asks to pause the automation. The result is the automation without definitions.",
			pauseAutomation),
		resumeAutomationTool(),
		newTool(ToolInfo{
			Name:           "stop_automation",
			Title:          "Stop automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annDestructive(),
		}, "Stops an active or paused automation: no run starts, and live runs go on to their end. An event while "+
			"it is stopped never starts a run, also after a resume. Use it only when the user asks to stop the "+
			"automation. The result is the automation without definitions.",
			stopAutomation),
		newTool(ToolInfo{
			Name:           "cancel_automation_runs",
			Title:          "Cancel automation runs",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annDestructive(),
		}, "Ends every live run of an automation as cancelled, test runs among them, shortly after the answer. "+
			"The automation's state does not change. Use it only when the user asks to cancel the runs. The "+
			"result is AhaSend's confirmation.",
			cancelAutomationRuns),
		newTool(ToolInfo{
			Name:           "list_automation_versions",
			Title:          "List automation versions",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read"},
			Annotations:    annRead(),
		}, "Lists the versions of an automation, newest first: the draft version, the published version and the "+
			"retired ones that later publishes replaced. The copies of the draft version that test runs use are "+
			"left out. Use it to see earlier versions. Each version comes without its definition unless "+
			"with_definitions is true. The result holds one page and a next_cursor for the page after it.",
			listAutomationVersions),
		newTool(ToolInfo{
			Name:           "get_automation_stats",
			Title:          "Get automation stats",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read"},
			Annotations:    annRead(),
		}, "Returns the numbers of each step of an automation, over all its runs but test runs: the visits by "+
			"exit, outcome and cause (exits), where the cause says why runs ended, such as an unsubscribe, an exit "+
			"rule or a cancel; the runs in the step now (in_step); the runs that entered it (entered); and the email "+
			"counts of a send_email step (messages), unsubscribes among them. With from_time or to_time, each "+
			"number but in_step counts what happened in that window. A number that AhaSend did not read in time is "+
			"missing; call again later. Use it to see how runs move through an automation and how its emails do.",
			getAutomationStats),
		newTool(ToolInfo{
			Name:           "preview_automation",
			Title:          "Preview automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Counts, per trigger of a definition, the stored events of a window of at most 30 days that the "+
			"trigger matches, and the runs that the entry rule would have started from them. It saves nothing. "+
			"Use it before a save or a publish to check that the triggers and the entry rule match what the user "+
			"means. The steps, start and exit rules can be unfinished. A count that AhaSend did not read in time "+
			"is missing. "+automationDefinitionNote,
			previewAutomation),
		newTool(ToolInfo{
			Name:           "simulate_automation",
			Title:          "Simulate automation",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Runs a definition for one contact without acting: no email goes out, no contact or list changes, and "+
			"waits are skipped. Use it to check the path that a contact takes through the steps. A definition "+
			"with any problem is refused. Name the contact by contact_id, email or external_id. The run starts "+
			"from the contact's stored event event_id or, without it, from the trigger at trigger_position with "+
			"data. The result holds how the run ended, each step it went through with what the step would have "+
			"done, and the run data at the end. "+contactStrangerNote+" "+automationDefinitionNote,
			simulateAutomation),
		newTool(ToolInfo{
			Name:           "list_automation_runs",
			Title:          "List automation runs",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Lists the runs of an automation, newest first, test runs among them, or only the runs in status. A "+
			"run is one contact's way through the steps. Use it to see which contacts are in the automation, "+
			"where they are, and how their runs ended. A run is kept 30 days after it ends. Each run holds its "+
			"status, its step, its times and what started it; get_automation_run adds the steps it went "+
			"through. "+contactStrangerNote+" The result holds one page and a next_cursor for the page after it.",
			listAutomationRuns),
		newTool(ToolInfo{
			Name:           "get_automation_run",
			Title:          "Get automation run",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Returns one run of an automation with what started it and its visits: each step that the run left "+
			"or ended in, in order, with the exit, the outcome and what the step reports. Use it to see why a run "+
			"took its path or ended, and which step a test run waits in before skip_automation_run_wait or "+
			"send_automation_run_event. The visit of an email step has the message_id of the email it sent, "+
			"which get_message and diagnose_message take. "+contactStrangerNote,
			getAutomationRun),
		newTool(ToolInfo{
			Name:           "list_contact_automation_runs",
			Title:          "List a contact's automation runs",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Lists the runs of one contact, found by ID or email address, in every automation that is not "+
			"deleted, newest first, test runs among them. Use it to see which automations a contact is in or "+
			"went through. A run is kept 30 days after it ends. "+contactStrangerNote+" The result holds one page "+
			"and a next_cursor for the page after it.",
			listContactAutomationRuns),
		newTool(ToolInfo{
			Name:           "start_automation_test_run",
			Title:          "Start automation test run",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write", "contacts:read"},
			Annotations:    annWriteOpenWorld(),
		}, "Starts a test run of an automation's draft or published version for one contact, as the trigger at "+
			"trigger_position would start it. Name the contact by one of contact_id, email and external_id. A "+
			"test run acts for real on its contact: its emails go out, and the contact and its lists change. "+
			"sandbox makes each email a sandbox message, which is not delivered, while the other steps still "+
			"act; prefer sandbox to check a path without delivering. Use it to check an automation before or "+
			"after a publish. A test run starts also when the automation is not active, and a test run of a "+
			"paused automation is held in its step until the automation is resumed. Its clock moves only with "+
			"skip_automation_run_wait, so no delay or time-out ends by itself. A wait_for_event step goes on "+
			"when it gets its event: from send_automation_run_event, or a stored event of the contact that the "+
			"step waits for, such as one from send_event. A test run that stays in one step for 7 days ends as "+
			"cancelled. A draft version with any problem is refused. A test of the draft version without "+
			"sandbox also refuses an email that would not pass the content checks of a publish (the unsubscribe "+
			"link aside); a sandbox test makes none of those checks, so a sandbox test that starts does not show "+
			"that a publish will pass. A test of a marketing draft version without sandbox counts each of its "+
			"email steps toward the account's daily test emails, which campaign tests count too; a sandbox test "+
			"and a test of the published version count none. The result is the run; get_automation_run shows the "+
			"steps it went through.",
			startAutomationTestRun),
		newTool(ToolInfo{
			Name:           "skip_automation_run_wait",
			Title:          "Skip test run wait",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annWriteOpenWorld(),
		}, "Moves a test run's clock to the end of its wait in step_id, the step that get_automation_run shows "+
			"it in, and the run goes on: a delay step leaves, and a wait_for_event step leaves by timeout. The "+
			"steps after it act for real, emails among them. Use it to take a test run past a wait. A repeat "+
			"after the run moved on changes nothing. It is refused with 409 when the run is not a test run "+
			"waiting at that step. The result is AhaSend's confirmation.",
			skipAutomationRunWait),
		newTool(ToolInfo{
			Name:           "send_automation_run_event",
			Title:          "Send test run event",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annWriteOpenWorld(),
		}, "Gives a test run at a wait_for_event step (step_id) the event that the step waits for, with data, "+
			"and the run goes on by received. The event is for this run only: it is not stored and starts, wakes "+
			"or ends no other run. It can end this run by an exit rule, as a stored event would. The steps after "+
			"it act for real, emails among them. Use it to test the path after an event without sending a real "+
			"one. It is refused with 409 when the run is not a test run at that step, or the step has its event "+
			"already. The result is AhaSend's confirmation.",
			sendAutomationRunEvent),
		newTool(ToolInfo{
			Name:           "cancel_automation_run",
			Title:          "Cancel automation run",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"automations:write"},
			Annotations:    annDestructive(),
		}, "Ends one live run of an automation, a test run or not, as cancelled. It is refused with 409 when the "+
			"run has ended. Use it only when the user asks to cancel the run. The result is AhaSend's "+
			"confirmation.",
			cancelAutomationRun),
	}
}

// staleRevisionError refuses a save or a publish whose revision is not the
// automation's. It never gives the current revision, so the agent reads the
// automation before it saves again.
func staleRevisionError(action, kind string) *toolError {
	return &toolError{kind: kind, message: "The automation changed after the revision you read, so nothing was " +
		action + ". Read it again with get_automation, make the change on what it returns, and send its revision."}
}

// checkRevision refuses a revision input below 1 before any call.
func checkRevision(revision int64) error {
	if revision < 1 {
		return invalidInput("revision must be 1 or more: send the revision of the automation as you read it, " +
			"from get_automation.")
	}
	return nil
}

// isPreconditionFailed reports whether err is the API's 412 answer to an
// If-Match revision that is not the automation's.
func isPreconditionFailed(err error) bool {
	var apiErr *api.APIError
	return errors.As(err, &apiErr) && apiErr.Type == api.ErrorTypePreconditionFailed
}

// Definitions.

// definitionRequest reads a definition input into the SDK's type, and returns
// nil for no definition. It refuses a value that the SDK cannot read, named by
// its part, and a key that the SDK does not read, named by its path, since
// either would otherwise be dropped without a word.
func definitionRequest(raw map[string]any) (*common.AutomationDefinition, error) {
	if raw == nil {
		return nil, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, invalidInput("definition: %v", err)
	}
	var d common.AutomationDefinition
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, definitionPartError(raw, err)
	}
	if d.SchemaVersion == 0 {
		d.SchemaVersion = common.AutomationSchemaVersion
	}
	encoded, err := jsonObject(d)
	if err != nil {
		return nil, invalidInput("definition: %v", err)
	}
	if err := checkDefinitionKeys(&d, raw, encoded); err != nil {
		return nil, err
	}
	return &d, nil
}

// definitionPart is a top-level part of a definition.
type definitionPart struct {
	key string
	// value returns a new value of the part: the list of a list part.
	value func() any
	// item returns a new item of a list part, nil for a part that is no list.
	item func() any
}

// definitionParts are the parts of a definition in their order.
var definitionParts = []definitionPart{
	{key: "schema_version", value: func() any { return new(int) }},
	{key: "triggers", value: func() any { return new([]common.AutomationTrigger) }, item: func() any { return new(common.AutomationTrigger) }},
	{key: "entry", value: func() any { return new(common.AutomationEntry) }},
	{key: "exit_on", value: func() any { return new([]common.AutomationExitRule) }, item: func() any { return new(common.AutomationExitRule) }},
	{key: "start", value: func() any { return new(string) }},
	{key: "steps", value: func() any { return new([]common.AutomationStep) }, item: func() any { return new(common.AutomationStep) }},
}

// definitionPartError names the first part of a definition that fails to
// decode alone, with the SDK's error, or the definition when none does, as
// with a top-level key in another case. The SDK's condition rules and values
// decode with their own json.Unmarshal, so the field that its error names is
// not rooted at the part, and no path is built from it.
func definitionPartError(raw map[string]any, decodeErr error) error {
	for _, part := range definitionParts {
		value, ok := raw[part.key]
		if !ok {
			continue
		}
		items, isList := value.([]any)
		if part.item == nil || !isList {
			if err := decodeJSON(value, part.value()); err != nil {
				return invalidInput("%s: %v", part.key, err)
			}
			continue
		}
		for i, item := range items {
			if err := decodeJSON(item, part.item()); err != nil {
				path := fmt.Sprintf("%s[%d]", part.key, i)
				if !isTypedObject(item) {
					return invalidInput("%s: %v. Each trigger, exit rule and step is an object with a type.", path, err)
				}
				return invalidInput("%s: %v", path, err)
			}
		}
	}
	return invalidInput("definition: %v", decodeErr)
}

// isTypedObject reports whether a JSON value is an object with a string type.
func isTypedObject(v any) bool {
	object, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, ok = object["type"].(string)
	return ok
}

// checkDefinitionKeys refuses a key of the input that the SDK's encoding of
// the decoded definition lacks under the same name: Go ignores a key it does
// not read and matches a key in any case, so "filtr" or "Filter" would save a
// broader automation. A trigger, exit rule or step of a type that the SDK does
// not know passes whole, and the API judges it.
func checkDefinitionKeys(d *common.AutomationDefinition, in, out map[string]any) error {
	for _, key := range slices.Sorted(maps.Keys(in)) {
		value := in[key]
		if isEmptyJSON(value) {
			continue
		}
		encoded, ok := out[key]
		if !ok {
			return notAKey(key, "the definition")
		}
		var err error
		switch key {
		case "triggers":
			err = checkItemKeys(key, "trigger", value, encoded, func(i int) bool { return len(d.Triggers[i].Unknown) > 0 })
		case "exit_on":
			err = checkItemKeys(key, "exit rule", value, encoded, func(i int) bool { return len(d.ExitOn[i].Unknown) > 0 })
		case "steps":
			err = checkItemKeys(key, "step", value, encoded, func(i int) bool { return len(d.Steps[i].Unknown) > 0 })
		case "entry":
			err = checkKeys(key, "the entry", value, encoded, nil)
		default:
			err = checkKeys(key, "this object", value, encoded, nil)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkItemKeys checks the keys of each trigger, exit rule or step (kind) of
// a list part but those of a type that the SDK does not know. A step's config
// has a name of its own.
func checkItemKeys(key, kind string, in, out any, unknown func(i int) bool) error {
	items, _ := in.([]any)
	encoded, _ := out.([]any)
	for i := range min(len(items), len(encoded)) {
		if unknown(i) {
			continue
		}
		item, _ := items[i].(map[string]any)
		typ, _ := item["type"].(string)
		object := withArticle(typ) + " " + kind
		var named map[string]string
		if kind == "step" {
			named = map[string]string{"config": "the config of " + object}
		}
		if err := checkKeys(fmt.Sprintf("%s[%d]", key, i), object, items[i], encoded[i], named); err != nil {
			return err
		}
	}
	return nil
}

// checkKeys refuses a key of in, the input at path, that out, the SDK's
// encoding of it, lacks under the same name, and walks the objects and arrays
// inside, item by item. object names the object at path; an object inside it
// is "this object", or the name that named gives for its key. A key whose
// value is empty is skipped, since the SDK drops most empty values.
func checkKeys(path, object string, in, out any, named map[string]string) error {
	switch in := in.(type) {
	case map[string]any:
		out, _ := out.(map[string]any)
		for _, key := range slices.Sorted(maps.Keys(in)) {
			if isEmptyJSON(in[key]) {
				continue
			}
			keyPath := path + "." + key
			encoded, ok := out[key]
			if !ok {
				return notAKey(keyPath, object)
			}
			child := "this object"
			if name, ok := named[key]; ok {
				child = name
			}
			if err := checkKeys(keyPath, child, in[key], encoded, nil); err != nil {
				return err
			}
		}
	case []any:
		out, _ := out.([]any)
		for i := range min(len(in), len(out)) {
			if err := checkKeys(fmt.Sprintf("%s[%d]", path, i), "this object", in[i], out[i], nil); err != nil {
				return err
			}
		}
	}
	return nil
}

func notAKey(path, object string) *toolError {
	return invalidInput("%s is not a key of %s.", path, object)
}

// withArticle puts "a" or "an" before a type, such as "an event" or "a delay".
func withArticle(typ string) string {
	if typ != "" && strings.ContainsRune("aeiou", rune(typ[0])) {
		return "an " + typ
	}
	return "a " + typ
}

// isEmptyJSON reports whether a decoded JSON value is "", {}, [] or null.
func isEmptyJSON(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case map[string]any:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// decodeJSON decodes a decoded JSON value into target.
func decodeJSON(v, target any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, target)
}

// jsonObject encodes v and decodes it into a map.
func jsonObject(v any) (map[string]any, error) {
	var out map[string]any
	return out, decodeJSON(v, &out)
}

// definitionOutput shows a definition read from the API in the form that the
// tools take it.
func definitionOutput(d *common.AutomationDefinition) (map[string]any, error) {
	if d == nil {
		return nil, nil
	}
	out, err := jsonObject(d)
	if err != nil {
		return nil, &toolError{kind: ErrorKindAPI5xx, message: fmt.Sprintf("AhaSend returned a definition that "+
			"the tool cannot show: %v.", err)}
	}
	return out, nil
}

// Outputs.

// automationVersionSummary is one version of an automation without its
// definition.
type automationVersionSummary struct {
	ID          string     `json:"id" jsonschema:"Version ID."`
	Number      int        `json:"number" jsonschema:"The version's number; a later version has a higher number."`
	Status      string     `json:"status" jsonschema:"draft; validating, a draft version whose publish waits for the content checks of its emails; published, the version that new runs start on; or retired, replaced by a later publish, with its live runs finishing on it."`
	CheckNote   string     `json:"check_note,omitempty" jsonschema:"Which email step did not pass the content check of a publish, and what to do; missing on every other version."`
	CreatedAt   time.Time  `json:"created_at" jsonschema:"When the version was created."`
	PublishedAt *time.Time `json:"published_at,omitempty" jsonschema:"When the version was published; missing for a draft version."`
}

func automationVersionSummaryFrom(v *responses.AutomationVersion) *automationVersionSummary {
	if v == nil {
		return nil
	}
	return &automationVersionSummary{
		ID:          v.ID.String(),
		Number:      v.Number,
		Status:      v.Status,
		CheckNote:   deref(v.CheckNote),
		CreatedAt:   v.CreatedAt,
		PublishedAt: v.PublishedAt,
	}
}

// automationVersionOutput is one version of an automation, with its
// definition when the tool keeps it.
type automationVersionOutput struct {
	automationVersionSummary
	Definition map[string]any `json:"definition,omitempty" jsonschema:"The version's definition in the API's form, the form that create_automation, update_automation, preview_automation and simulate_automation take."`
}

// automationVersionFrom returns a version, with its definition when
// withDefinition is set.
func automationVersionFrom(v *responses.AutomationVersion, withDefinition bool) (*automationVersionOutput, error) {
	if v == nil {
		return nil, nil
	}
	out := &automationVersionOutput{automationVersionSummary: *automationVersionSummaryFrom(v)}
	if !withDefinition {
		return out, nil
	}
	definition, err := definitionOutput(v.Definition)
	if err != nil {
		return nil, err
	}
	out.Definition = definition
	return out, nil
}

// automationSummary is an automation without its problems.
type automationSummary struct {
	ID          string                    `json:"id" jsonschema:"Automation ID."`
	Name        string                    `json:"name" jsonschema:"Automation name; names are not unique."`
	Type        string                    `json:"type" jsonschema:"marketing: its emails are campaign templates, with an unsubscribe link, to contacts who may get marketing email; transactional: its emails are transactional templates."`
	State       string                    `json:"state" jsonschema:"draft: nothing is published, and only test runs run; active: the triggers start runs; paused: no run starts, and live runs hold in their step; stopped: no run starts, and live runs go on to their end."`
	Timezone    string                    `json:"timezone" jsonschema:"The IANA time zone that relative times and days in the conditions are read in."`
	Revision    int64                     `json:"revision" jsonschema:"Raised by one on each update. update_automation and publish_automation take it, and refuse when the automation changed after it."`
	ActiveSince *time.Time                `json:"active_since,omitempty" jsonschema:"When the automation last became active; a trigger from before it starts no run. Missing until the first publish."`
	CreatedAt   time.Time                 `json:"created_at" jsonschema:"When the automation was created."`
	UpdatedAt   time.Time                 `json:"updated_at" jsonschema:"When the automation was last changed."`
	Published   *automationVersionSummary `json:"published,omitempty" jsonschema:"The version that new runs start on, without its definition; missing until the first publish."`
	Draft       *automationVersionSummary `json:"draft,omitempty" jsonschema:"The draft version, which update_automation writes and a publish publishes, without its definition; missing when the automation has none, as after a publish."`
}

func automationSummaryFrom(a *responses.Automation) automationSummary {
	return automationSummary{
		ID:          a.ID.String(),
		Name:        a.Name,
		Type:        a.Type,
		State:       a.State,
		Timezone:    a.Timezone,
		Revision:    a.Revision,
		ActiveSince: a.ActiveSince,
		CreatedAt:   a.CreatedAt,
		UpdatedAt:   a.UpdatedAt,
		Published:   automationVersionSummaryFrom(a.Published),
		Draft:       automationVersionSummaryFrom(a.Draft),
	}
}

// automationProblem is one problem of a draft version.
type automationProblem struct {
	Path    string `json:"path" jsonschema:"Where the problem is in the definition, such as steps[2].config.template_id."`
	Message string `json:"message" jsonschema:"What is wrong there."`
}

// automationOutput is an automation with its draft version's problems.
type automationOutput struct {
	automationSummary
	Problems      []automationProblem `json:"problems" jsonschema:"The first 100 problems of the draft version: what it lacks and what a publish refuses. Empty for a draft version without problems and for no draft version."`
	ProblemsTotal int                 `json:"problems_total" jsonschema:"How many problems the draft version has in all, which can be more than problems lists."`
}

func automationOutputFrom(a *responses.Automation) automationOutput {
	out := automationOutput{automationSummary: automationSummaryFrom(a), Problems: []automationProblem{}}
	for _, p := range a.Problems[:min(len(a.Problems), maxAutomationProblems)] {
		out.Problems = append(out.Problems, automationProblem{Path: p.Path, Message: p.Message})
	}
	out.ProblemsTotal = len(a.Problems)
	if a.ProblemsTotal != nil {
		out.ProblemsTotal = *a.ProblemsTotal
	}
	return out
}

// Handlers.

type automationsOutput struct {
	Automations []automationSummary `json:"automations" jsonschema:"This page's automations, without definitions."`
	pageOutput
}

func listAutomations(ctx context.Context, env *toolEnv, in pageInput) (automationsOutput, error) {
	page, err := in.params()
	if err != nil {
		return automationsOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.GetAutomations(ctx, env.accountID, requests.GetAutomationsParams{
		Limit: page.Limit,
		After: page.After,
	})
	if err != nil {
		return automationsOutput{}, err
	}
	out := automationsOutput{Automations: []automationSummary{}, pageOutput: contactPageOutputFrom(resp.Pagination)}
	for i := range resp.Data {
		out.Automations = append(out.Automations, automationSummaryFrom(&resp.Data[i]))
	}
	return out, nil
}

type automationIDInput struct {
	AutomationID string `json:"automation_id" jsonschema:"Automation ID."`
}

// automationDetail is an automation as get_automation returns it: its
// Published and Draft, with their definitions, take the place of the
// summary's.
type automationDetail struct {
	automationOutput
	Published *automationVersionOutput `json:"published,omitempty" jsonschema:"The version that new runs start on, with its definition; missing until the first publish."`
	Draft     *automationVersionOutput `json:"draft,omitempty" jsonschema:"The draft version, which update_automation writes and a publish publishes, with its definition; missing when the automation has none, as after a publish."`
}

func getAutomation(ctx context.Context, env *toolEnv, in automationIDInput) (automationDetail, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationDetail{}, err
	}
	a, _, err := env.client.AutomationsAPI.GetAutomation(ctx, env.accountID, id)
	if err != nil {
		return automationDetail{}, err
	}
	out := automationDetail{automationOutput: automationOutputFrom(a)}
	if out.Published, err = automationVersionFrom(a.Published, true); err != nil {
		return automationDetail{}, err
	}
	if out.Draft, err = automationVersionFrom(a.Draft, true); err != nil {
		return automationDetail{}, err
	}
	return out, nil
}

type createAutomationInput struct {
	Name       string         `json:"name" jsonschema:"Automation name; names are not unique."`
	Type       string         `json:"type" jsonschema:"marketing or transactional. A marketing automation sends campaign templates, with an unsubscribe link, to contacts who may get marketing email; a transactional one sends transactional templates."`
	Timezone   string         `json:"timezone,omitempty" jsonschema:"IANA time zone, such as Europe/Berlin, that relative times and days in the conditions are read in. Default UTC."`
	Definition map[string]any `json:"definition,omitempty" jsonschema:"The first draft version: a definition in the API's form, the form get_automation returns. Without it, the automation has no draft version until update_automation gives it one."`
}

func createAutomation(ctx context.Context, env *toolEnv, in createAutomationInput) (automationOutput, error) {
	definition, err := definitionRequest(in.Definition)
	if err != nil {
		return automationOutput{}, err
	}
	a, _, err := env.client.AutomationsAPI.CreateAutomation(ctx, env.accountID, requests.CreateAutomationRequest{
		Name:       in.Name,
		Type:       strings.TrimSpace(in.Type),
		Timezone:   optionalString(strings.TrimSpace(in.Timezone)),
		Definition: definition,
	})
	if err != nil {
		return automationOutput{}, err
	}
	return automationOutputFrom(a), nil
}

type updateAutomationInput struct {
	AutomationID string         `json:"automation_id" jsonschema:"Automation ID."`
	Revision     int64          `json:"revision" jsonschema:"The automation's revision as you read it, from get_automation, list_automations, or the result of create_automation or update_automation."`
	Name         string         `json:"name,omitempty" jsonschema:"New name."`
	Type         string         `json:"type,omitempty" jsonschema:"New type, marketing or transactional; it changes only before the first publish."`
	Timezone     string         `json:"timezone,omitempty" jsonschema:"New IANA time zone, such as Europe/Berlin. It applies at once, also to the steps that live runs still have to do."`
	Definition   map[string]any `json:"definition,omitempty" jsonschema:"A new draft version, replacing the draft version: a definition in the API's form, the form get_automation returns."`
}

func updateAutomation(ctx context.Context, env *toolEnv, in updateAutomationInput) (automationOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationOutput{}, err
	}
	if err := checkRevision(in.Revision); err != nil {
		return automationOutput{}, err
	}
	definition, err := definitionRequest(in.Definition)
	if err != nil {
		return automationOutput{}, err
	}
	a, _, err := env.client.AutomationsAPI.UpdateAutomation(ctx, env.accountID, id, requests.UpdateAutomationRequest{
		Name:       optionalString(in.Name),
		Type:       optionalString(strings.TrimSpace(in.Type)),
		Timezone:   optionalString(strings.TrimSpace(in.Timezone)),
		Definition: definition,
	}, api.WithIfMatchRevision(in.Revision))
	if err != nil {
		if isPreconditionFailed(err) {
			return automationOutput{}, staleRevisionError("saved", ErrorKindAPI4xx)
		}
		return automationOutput{}, err
	}
	return automationOutputFrom(a), nil
}

func deleteAutomation(ctx context.Context, env *toolEnv, in automationIDInput) (confirmationOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.DeleteAutomation(ctx, env.accountID, id)
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}

func pauseAutomation(ctx context.Context, env *toolEnv, in automationIDInput) (automationSummary, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationSummary{}, err
	}
	a, _, err := env.client.AutomationsAPI.PauseAutomation(ctx, env.accountID, id)
	if err != nil {
		return automationSummary{}, err
	}
	return automationSummaryFrom(a), nil
}

func stopAutomation(ctx context.Context, env *toolEnv, in automationIDInput) (automationSummary, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationSummary{}, err
	}
	a, _, err := env.client.AutomationsAPI.StopAutomation(ctx, env.accountID, id)
	if err != nil {
		return automationSummary{}, err
	}
	return automationSummaryFrom(a), nil
}

func cancelAutomationRuns(ctx context.Context, env *toolEnv, in automationIDInput) (confirmationOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.CancelAutomationRuns(ctx, env.accountID, id)
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}

// listAutomationVersionsInput has its own limit and cursor, because the API
// takes at most 20 versions a page and pageInput allows 100.
type listAutomationVersionsInput struct {
	AutomationID    string `json:"automation_id" jsonschema:"Automation ID."`
	Limit           int    `json:"limit,omitempty" jsonschema:"Number of versions to return, from 1 to 20. Default 10."`
	Cursor          string `json:"cursor,omitempty" jsonschema:"The next_cursor of the previous page, to read the page after it. Omit for the first page."`
	WithDefinitions bool   `json:"with_definitions,omitempty" jsonschema:"True to keep each version's definition in the result. Definitions can be large, so they are left out by default."`
}

type automationVersionsOutput struct {
	Versions []automationVersionOutput `json:"versions" jsonschema:"This page's versions, newest first, with their definitions only when with_definitions is true."`
	pageOutput
}

func listAutomationVersions(ctx context.Context, env *toolEnv, in listAutomationVersionsInput) (automationVersionsOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationVersionsOutput{}, err
	}
	if in.Limit < 0 || in.Limit > maxAutomationVersionsLimit {
		return automationVersionsOutput{}, invalidInput("limit must be from 1 to %d.", maxAutomationVersionsLimit)
	}
	limit := in.Limit
	if limit == 0 {
		limit = defaultAutomationVersionsLimit
	}
	resp, _, err := env.client.AutomationsAPI.GetAutomationVersions(ctx, env.accountID, id, requests.GetAutomationVersionsParams{
		Limit: ptr(int32(limit)),
		After: optionalString(in.Cursor),
	})
	if err != nil {
		return automationVersionsOutput{}, err
	}
	out := automationVersionsOutput{Versions: []automationVersionOutput{}, pageOutput: contactPageOutputFrom(resp.Pagination)}
	for i := range resp.Data {
		v, err := automationVersionFrom(&resp.Data[i], in.WithDefinitions)
		if err != nil {
			return automationVersionsOutput{}, err
		}
		out.Versions = append(out.Versions, *v)
	}
	return out, nil
}

type automationStatsInput struct {
	AutomationID string     `json:"automation_id" jsonschema:"Automation ID."`
	FromTime     *time.Time `json:"from_time,omitempty" jsonschema:"RFC 3339 start of the window, included. Without it the window has no start."`
	ToTime       *time.Time `json:"to_time,omitempty" jsonschema:"RFC 3339 end of the window, included, after from_time. Without it the window has no end."`
}

// exitCause is why a visit with the outcome exited ended its run.
type exitCause struct {
	Cause string `json:"cause,omitempty" jsonschema:"Why the run ended, for the outcome exited: unsubscribed, complained or removed_from_list, the built-in exits of a marketing automation when the contact unsubscribed, reported an email as spam or left the run's list; exit_rule, an exit rule of an event or a segment, whose event name is in event; exit_step, an exit step; not_sent, an email that the contact could not get, on a step whose next names no step for not_sent; cancelled, a cancel of the run, or a test run that stayed in one step for 7 days. Missing for every other outcome, and for the visits from before AhaSend recorded causes."`
	Event string `json:"event,omitempty" jsonschema:"The event name of the cause exit_rule, such as order.cancelled or segment.exited; missing for every other cause."`
}

// exitCauseFrom reads the cause and the event of a visit or an exit count of
// the API, which are nil for no cause.
func exitCauseFrom(cause, event *string) exitCause {
	return exitCause{Cause: deref(cause), Event: deref(event)}
}

// automationExitCount is the visits of a step with one exit, outcome and
// cause.
type automationExitCount struct {
	Exit    string `json:"exit,omitempty" jsonschema:"The exit that the runs left by, such as default or timeout; missing for the runs that ended in the step."`
	Outcome string `json:"outcome" jsonschema:"done, skipped (left by the exit with nothing done), failed or exited."`
	exitCause
	Count int `json:"count" jsonschema:"The visits with this exit, outcome and cause."`
}

// automationMessageCounts is the email counts of a send_email step.
type automationMessageCounts struct {
	ReceptionCount    int64 `json:"reception_count" jsonschema:"Emails of the step that AhaSend accepted."`
	DeliveredCount    int64 `json:"delivered_count" jsonschema:"Emails of the step that were delivered."`
	BouncedCount      int64 `json:"bounced_count" jsonschema:"Emails of the step that bounced; a bounce after a delivery moves that delivery here."`
	SuppressedCount   int64 `json:"suppressed_count" jsonschema:"Emails of the step not sent because the recipient was suppressed."`
	ComplainedCount   int64 `json:"complained_count" jsonschema:"Spam complaints about the emails of the step."`
	UnsubscribedCount int64 `json:"unsubscribed_count" jsonschema:"Recipients who unsubscribed through the unsubscribe link of an email of the step or their mail program's unsubscribe button. A recipient counts once for each email, unless they subscribe again and unsubscribe again."`
	OpenedCount       int64 `json:"opened_count" jsonschema:"Opens of the emails of the step. It counts events, so one email can add more than one, and it is not fully accurate: AhaSend makes a reasonable effort to filter out bots and scanners."`
	ClickedCount      int64 `json:"clicked_count" jsonschema:"Clicks in the emails of the step. It counts events, so one email can add more than one, and it is not fully accurate: AhaSend makes a reasonable effort to filter out bots and scanners."`
}

// automationStepStats is the numbers of one step.
type automationStepStats struct {
	StepID   string                   `json:"step_id" jsonschema:"Step ID."`
	StepType string                   `json:"step_type,omitempty" jsonschema:"The step's type, such as send_email; missing for a step that only runs of other versions name."`
	Entered  *int                     `json:"entered,omitempty" jsonschema:"Runs that entered the step. Missing when AhaSend did not read it in time."`
	InStep   *int                     `json:"in_step,omitempty" jsonschema:"Live runs in the step now, active or paused; no window bounds it. Missing when AhaSend did not read it in time."`
	Exits    *[]automationExitCount   `json:"exits,omitempty" jsonschema:"The visits of the step by exit, outcome and cause. Missing when AhaSend did not read them in time."`
	Messages *automationMessageCounts `json:"messages,omitempty" jsonschema:"The email counts of a send_email step, of the emails of runs that are not test runs. Missing for a step that sends no email, and when AhaSend did not read them in time."`
}

type automationStatsOutput struct {
	AutomationID string                `json:"automation_id" jsonschema:"Automation ID."`
	Steps        []automationStepStats `json:"steps" jsonschema:"The steps of the published version in its order, then, by ID, the steps that only the runs, visits and email counts of other versions name."`
}

func getAutomationStats(ctx context.Context, env *toolEnv, in automationStatsInput) (automationStatsOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationStatsOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.GetAutomationStatistics(ctx, env.accountID, id, requests.GetAutomationStatisticsParams{
		FromTime: in.FromTime,
		ToTime:   in.ToTime,
	})
	if err != nil {
		return automationStatsOutput{}, err
	}
	out := automationStatsOutput{AutomationID: resp.AutomationID.String(), Steps: []automationStepStats{}}
	for _, s := range resp.Steps {
		step := automationStepStats{StepID: s.StepID, StepType: deref(s.StepType), Entered: s.Entered, InStep: s.InStep}
		if s.Exits != nil {
			exits := []automationExitCount{}
			for _, e := range s.Exits {
				exits = append(exits, automationExitCount{
					Exit: deref(e.Exit), Outcome: e.Outcome, exitCause: exitCauseFrom(e.Cause, e.Event), Count: e.Count,
				})
			}
			step.Exits = &exits
		}
		if m := s.Messages; m != nil {
			step.Messages = &automationMessageCounts{
				ReceptionCount:    m.ReceptionCount,
				DeliveredCount:    m.DeliveredCount,
				BouncedCount:      m.BouncedCount,
				SuppressedCount:   m.SuppressedCount,
				ComplainedCount:   m.ComplainedCount,
				UnsubscribedCount: m.UnsubscribedCount,
				OpenedCount:       m.OpenedCount,
				ClickedCount:      m.ClickedCount,
			}
		}
		out.Steps = append(out.Steps, step)
	}
	return out, nil
}

type previewAutomationInput struct {
	Type       string         `json:"type" jsonschema:"The type of the automation that the definition is for: marketing or transactional."`
	Definition map[string]any `json:"definition" jsonschema:"The definition to preview, in the API's form, the form get_automation returns. Only its triggers and its entry need to be finished."`
	Timezone   string         `json:"timezone,omitempty" jsonschema:"IANA time zone, such as Europe/Berlin, that relative times and days in the conditions are read in. Default UTC."`
	FromTime   *time.Time     `json:"from_time,omitempty" jsonschema:"RFC 3339 start of the window, included. Default 30 days before to_time."`
	ToTime     *time.Time     `json:"to_time,omitempty" jsonschema:"RFC 3339 end of the window, included. Default now, and a later time is now."`
}

// automationTriggerPreview is the counts of one trigger.
type automationTriggerPreview struct {
	Position int  `json:"position" jsonschema:"The trigger's position in triggers, from 0."`
	Events   *int `json:"events,omitempty" jsonschema:"Stored events of the window that the trigger matches first. Missing when AhaSend did not read them in time."`
	Runs     *int `json:"runs,omitempty" jsonschema:"Runs that those events would have started under the entry rule. Missing when AhaSend did not read them in time."`
}

type automationPreviewOutput struct {
	FromTime time.Time                  `json:"from_time" jsonschema:"Start of the window that the preview read, included."`
	ToTime   time.Time                  `json:"to_time" jsonschema:"End of the window that the preview read, included."`
	Triggers []automationTriggerPreview `json:"triggers" jsonschema:"The counts of each trigger, in the order of triggers."`
}

func previewAutomation(ctx context.Context, env *toolEnv, in previewAutomationInput) (automationPreviewOutput, error) {
	definition, err := requiredDefinition(in.Definition)
	if err != nil {
		return automationPreviewOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.PreviewAutomation(ctx, env.accountID, requests.PreviewAutomationRequest{
		Type:       strings.TrimSpace(in.Type),
		Timezone:   optionalString(strings.TrimSpace(in.Timezone)),
		Definition: *definition,
		FromTime:   in.FromTime,
		ToTime:     in.ToTime,
	})
	if err != nil {
		return automationPreviewOutput{}, err
	}
	out := automationPreviewOutput{FromTime: resp.FromTime, ToTime: resp.ToTime, Triggers: []automationTriggerPreview{}}
	for _, t := range resp.Triggers {
		out.Triggers = append(out.Triggers, automationTriggerPreview{Position: t.Position, Events: t.Events, Runs: t.Runs})
	}
	return out, nil
}

// requiredDefinition reads the definition input of a tool that needs one.
func requiredDefinition(raw map[string]any) (*common.AutomationDefinition, error) {
	definition, err := definitionRequest(raw)
	if err != nil {
		return nil, err
	}
	if definition == nil {
		return nil, invalidInput("definition is required.")
	}
	return definition, nil
}

type simulateAutomationInput struct {
	Type            string         `json:"type" jsonschema:"The type of the automation that the definition is for: marketing or transactional."`
	Definition      map[string]any `json:"definition" jsonschema:"The definition to simulate, in the API's form, the form get_automation returns. It must have no problems."`
	Timezone        string         `json:"timezone,omitempty" jsonschema:"IANA time zone, such as Europe/Berlin, that relative times and days in the conditions are read in. Default UTC."`
	ContactID       string         `json:"contact_id,omitempty" jsonschema:"The contact's ID. Name the contact by one of contact_id, email and external_id."`
	Email           string         `json:"email,omitempty" jsonschema:"The contact's email address."`
	ExternalID      string         `json:"external_id,omitempty" jsonschema:"The contact's external ID: your own ID for the contact."`
	EventID         string         `json:"event_id,omitempty" jsonschema:"The ID of a stored event of the contact, from send_event or list_events, that starts the run by the first trigger that matches it."`
	TriggerPosition *int           `json:"trigger_position,omitempty" jsonschema:"Without event_id: the position in triggers, from 0, of the trigger that starts the run. Default the first trigger."`
	Data            map[string]any `json:"data,omitempty" jsonschema:"Without event_id: the event's data, for an event trigger. It is converted to the types of the event's name, and the trigger's filter does not apply."`
}

// automationSimulatedStep is a simulated run's visit of one step.
type automationSimulatedStep struct {
	StepID    string         `json:"step_id" jsonschema:"Step ID."`
	StepType  string         `json:"step_type" jsonschema:"The step's type, such as send_email."`
	EnteredAt time.Time      `json:"entered_at" jsonschema:"When the run reached the step."`
	LeftAt    time.Time      `json:"left_at" jsonschema:"When the run left the step, or ended in it."`
	Exit      string         `json:"exit,omitempty" jsonschema:"The exit that the run left by; missing when the run ended in the step."`
	Outcome   string         `json:"outcome" jsonschema:"done, skipped (left by the exit with nothing done), failed or exited."`
	Cause     string         `json:"cause,omitempty" jsonschema:"Why the run would end, for the outcome exited, such as exit_step for an exit step, or not_sent for an email that the contact could not get, on a step whose next names no step for not_sent. The causes are those of the visits of get_automation_run. Missing for every other outcome."`
	Event     string         `json:"event,omitempty" jsonschema:"The event name of the cause exit_rule, such as order.cancelled or segment.exited; missing for every other cause."`
	Detail    map[string]any `json:"detail,omitempty" jsonschema:"What the step would have done, such as the email it would have sent; missing when it reports nothing."`
}

type automationSimulationOutput struct {
	Status string                    `json:"status" jsonschema:"How the run ended: completed, exited or failed; or active when a step failed for now, which a live run would try again."`
	Reason string                    `json:"reason,omitempty" jsonschema:"Why the run ended, or why its step failed for now; missing for a completed run."`
	Steps  []automationSimulatedStep `json:"steps" jsonschema:"The steps that the run left or ended in, in order."`
	Data   map[string]any            `json:"data,omitempty" jsonschema:"The run data at the end, which conditions and emails read."`
}

func simulateAutomation(ctx context.Context, env *toolEnv, in simulateAutomationInput) (automationSimulationOutput, error) {
	definition, err := requiredDefinition(in.Definition)
	if err != nil {
		return automationSimulationOutput{}, err
	}
	contact, err := readContactKeys(in.ContactID, in.Email, in.ExternalID)
	if err != nil {
		return automationSimulationOutput{}, err
	}
	eventID, err := parseOptionalID("event_id", in.EventID)
	if err != nil {
		return automationSimulationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.SimulateAutomation(ctx, env.accountID, requests.SimulateAutomationRequest{
		Type:            strings.TrimSpace(in.Type),
		Timezone:        optionalString(strings.TrimSpace(in.Timezone)),
		Definition:      *definition,
		ContactID:       contact.contactID,
		Email:           contact.email,
		ExternalID:      contact.externalID,
		EventID:         eventID,
		TriggerPosition: in.TriggerPosition,
		Data:            in.Data,
	}, api.WithRetry(api.RetryConfig{Enabled: false}))
	if err != nil {
		if isUnavailable(err) {
			return automationSimulationOutput{}, slowReadError("AhaSend could not read the contact's events in " +
				"time. Call again in a moment.")
		}
		return automationSimulationOutput{}, err
	}
	out := automationSimulationOutput{
		Status: resp.Status,
		Reason: deref(resp.Reason),
		Steps:  []automationSimulatedStep{},
		Data:   resp.Data,
	}
	for _, s := range resp.Steps {
		out.Steps = append(out.Steps, automationSimulatedStep{
			StepID:    s.StepID,
			StepType:  s.StepType,
			EnteredAt: s.EnteredAt,
			LeftAt:    s.LeftAt,
			Exit:      deref(s.Exit),
			Outcome:   s.Outcome,
			Cause:     deref(s.Cause),
			Event:     deref(s.Event),
			Detail:    s.Detail,
		})
	}
	return out, nil
}

// Runs.

// automationRunTrigger is what started a run.
type automationRunTrigger struct {
	Type       string         `json:"type" jsonschema:"The type of the trigger that started the run: event, list, segment or contact."`
	Event      string         `json:"event" jsonschema:"A custom event's name for an event trigger; the contact event, such as contact.subscribed, for a list or contact trigger; segment.entered or segment.exited for a segment trigger."`
	EventID    string         `json:"event_id,omitempty" jsonschema:"The stored event's ID; missing for a segment trigger and for a test run."`
	OccurredAt time.Time      `json:"occurred_at" jsonschema:"When the event happened."`
	Data       map[string]any `json:"data,omitempty" jsonschema:"The event's data, which conditions and emails read as trigger.data: a custom event's data, the contact event's data for a list or contact trigger, or the segment_id for a segment trigger. Missing when it is empty."`
}

// automationRunOutput is one run of an automation for one contact.
type automationRunOutput struct {
	ID            string               `json:"id" jsonschema:"Run ID."`
	AutomationID  string               `json:"automation_id" jsonschema:"The run's automation."`
	VersionID     string               `json:"version_id" jsonschema:"The version that the run runs on. A test run of the draft version runs on a copy of it, which list_automation_versions leaves out."`
	ContactID     string               `json:"contact_id" jsonschema:"The run's contact."`
	Status        string               `json:"status" jsonschema:"active: live, in its step or waiting in it; paused: live and held in its step, because the automation is paused; completed: the run left a step by an exit with no next step; exited: an exit step, an exit rule, a built-in exit of a marketing automation (the contact unsubscribed, complained or left the run's list), or an email that the contact could not get with no not_sent step ended it; failed: a step failed for good; cancelled: a cancel ended it, or a test run stayed in one step for 7 days."`
	Reason        string               `json:"reason,omitempty" jsonschema:"Why the run ended; missing for a live run and for a completed one."`
	StepID        string               `json:"step_id" jsonschema:"The step that the run is in, or ended in."`
	Test          bool                 `json:"test" jsonschema:"True for a test run, which start_automation_test_run started. A test run acts for real on its contact, and counts in no entry rule."`
	Sandbox       bool                 `json:"sandbox" jsonschema:"True when the emails of a test run go to the sandbox and are not delivered."`
	CreatedAt     time.Time            `json:"created_at" jsonschema:"When the run started."`
	UpdatedAt     time.Time            `json:"updated_at" jsonschema:"When the run last changed."`
	EnteredStepAt time.Time            `json:"entered_step_at" jsonschema:"When the run reached its step."`
	WakeAt        *time.Time           `json:"wake_at,omitempty" jsonschema:"When the run is next due; a paused run is due only after a resume. Missing when the run has ended, and while a test run waits on its clock."`
	ClockAt       *time.Time           `json:"clock_at,omitempty" jsonschema:"The time on a test run's clock, which starts at the time of the start and moves only with skip_automation_run_wait. An email step reads the real time; every other step reads this clock. Missing for a run that is not a test run."`
	ClockWakeAt   *time.Time           `json:"clock_wake_at,omitempty" jsonschema:"The time on a test run's clock at which its wait ends. The run goes on after skip_automation_run_wait, or, at a wait_for_event step, after its event: send_automation_run_event, or a stored event from send_event. Missing when the run does not wait on its clock, and for a run that is not a test run."`
	EndedAt       *time.Time           `json:"ended_at,omitempty" jsonschema:"When the run ended; missing while it is live."`
	Trigger       automationRunTrigger `json:"trigger" jsonschema:"What started the run."`
}

func automationRunFrom(r *responses.AutomationRun) automationRunOutput {
	out := automationRunOutput{
		ID:            r.ID.String(),
		AutomationID:  r.AutomationID.String(),
		VersionID:     r.VersionID.String(),
		ContactID:     r.ContactID.String(),
		Status:        r.Status,
		Reason:        deref(r.Reason),
		StepID:        r.StepID,
		Test:          r.Test,
		Sandbox:       r.Sandbox,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
		EnteredStepAt: r.EnteredStepAt,
		WakeAt:        r.WakeAt,
		ClockAt:       r.ClockAt,
		ClockWakeAt:   r.ClockWakeAt,
		EndedAt:       r.EndedAt,
		Trigger: automationRunTrigger{
			Type:       r.Trigger.Type,
			Event:      r.Trigger.Event,
			OccurredAt: r.Trigger.OccurredAt,
			Data:       r.Trigger.Data,
		},
	}
	if r.Trigger.EventID != nil {
		out.Trigger.EventID = r.Trigger.EventID.String()
	}
	return out
}

type automationRunsOutput struct {
	Runs []automationRunOutput `json:"runs" jsonschema:"This page's runs, newest first."`
	pageOutput
}

func automationRunsFrom(resp *responses.PaginatedAutomationRunsResponse) automationRunsOutput {
	out := automationRunsOutput{Runs: []automationRunOutput{}, pageOutput: contactPageOutputFrom(resp.Pagination)}
	for i := range resp.Data {
		out.Runs = append(out.Runs, automationRunFrom(&resp.Data[i]))
	}
	return out
}

type listAutomationRunsInput struct {
	pageInput
	AutomationID string `json:"automation_id" jsonschema:"Automation ID."`
	Status       string `json:"status,omitempty" jsonschema:"Only the runs in this status: active, paused, completed, exited, failed or cancelled."`
}

func listAutomationRuns(ctx context.Context, env *toolEnv, in listAutomationRunsInput) (automationRunsOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationRunsOutput{}, err
	}
	page, err := in.params()
	if err != nil {
		return automationRunsOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.GetAutomationRuns(ctx, env.accountID, id, requests.GetAutomationRunsParams{
		Status: optionalString(strings.TrimSpace(in.Status)),
		Limit:  page.Limit,
		After:  page.After,
	})
	if err != nil {
		return automationRunsOutput{}, err
	}
	return automationRunsFrom(resp), nil
}

type automationRunInput struct {
	AutomationID string `json:"automation_id" jsonschema:"Automation ID."`
	RunID        string `json:"run_id" jsonschema:"Run ID."`
}

// ids reads the automation and run IDs.
func (in automationRunInput) ids() (automationID, runID uuid.UUID, err error) {
	if automationID, err = parseID("automation_id", in.AutomationID); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if runID, err = parseID("run_id", in.RunID); err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	return automationID, runID, nil
}

// automationStepVisit is a run's visit of one step.
type automationStepVisit struct {
	StepID    string     `json:"step_id" jsonschema:"Step ID."`
	StepType  string     `json:"step_type" jsonschema:"The step's type, such as send_email."`
	Seq       int        `json:"seq" jsonschema:"The run's step counter at the visit; it grows by one each time the run leaves a step."`
	EnteredAt time.Time  `json:"entered_at" jsonschema:"When the run reached the step."`
	LeftAt    time.Time  `json:"left_at" jsonschema:"When the run left the step, or ended in it."`
	ClockAt   *time.Time `json:"clock_at,omitempty" jsonschema:"The time on a test run's clock when the run left the step, or ended in it; missing for a run that is not a test run."`
	Exit      string     `json:"exit,omitempty" jsonschema:"The exit that the run left by, such as default or timeout; missing when the run ended in the step."`
	Outcome   string     `json:"outcome" jsonschema:"done, skipped (left by the exit with nothing done; detail says why), failed or exited."`
	exitCause
	Detail    map[string]any `json:"detail,omitempty" jsonschema:"What the step reports of the visit, such as why an email was not sent; missing when it reports nothing."`
	MessageID string         `json:"message_id,omitempty" jsonschema:"The ID of the email that an email step sent, which get_message and diagnose_message take; missing for every other visit."`
}

// automationRunDetail is a run with its visits.
type automationRunDetail struct {
	automationRunOutput
	Visits []automationStepVisit `json:"visits" jsonschema:"The steps that the run left or ended in, in order."`
}

func getAutomationRun(ctx context.Context, env *toolEnv, in automationRunInput) (automationRunDetail, error) {
	automationID, runID, err := in.ids()
	if err != nil {
		return automationRunDetail{}, err
	}
	r, _, err := env.client.AutomationsAPI.GetAutomationRun(ctx, env.accountID, automationID, runID)
	if err != nil {
		return automationRunDetail{}, err
	}
	out := automationRunDetail{automationRunOutput: automationRunFrom(&r.AutomationRun), Visits: []automationStepVisit{}}
	for _, v := range r.Visits {
		visit := automationStepVisit{
			StepID:    v.StepID,
			StepType:  v.StepType,
			Seq:       v.Seq,
			EnteredAt: v.EnteredAt,
			LeftAt:    v.LeftAt,
			ClockAt:   v.ClockAt,
			Exit:      deref(v.Exit),
			Outcome:   v.Outcome,
			exitCause: exitCauseFrom(v.Cause, v.Event),
			Detail:    v.Detail,
		}
		if v.MessageID != nil {
			visit.MessageID = v.MessageID.String()
		}
		out.Visits = append(out.Visits, visit)
	}
	return out, nil
}

type listContactAutomationRunsInput struct {
	pageInput
	Contact string `json:"contact" jsonschema:"The contact's ID or email address."`
}

func listContactAutomationRuns(ctx context.Context, env *toolEnv, in listContactAutomationRunsInput) (automationRunsOutput, error) {
	ref, err := contactRef(in.Contact)
	if err != nil {
		return automationRunsOutput{}, err
	}
	page, err := in.params()
	if err != nil {
		return automationRunsOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.GetContactAutomationRuns(ctx, env.accountID, ref, requests.GetContactAutomationRunsParams{
		Limit: page.Limit,
		After: page.After,
	})
	if err != nil {
		return automationRunsOutput{}, err
	}
	return automationRunsFrom(resp), nil
}

type startAutomationTestRunInput struct {
	AutomationID    string         `json:"automation_id" jsonschema:"Automation ID."`
	Version         string         `json:"version" jsonschema:"draft or published: the version that the run uses. A test of the draft version runs on a copy of it, so a later update_automation does not change the run."`
	ContactID       string         `json:"contact_id,omitempty" jsonschema:"The contact's ID. Name the contact by one of contact_id, email and external_id."`
	Email           string         `json:"email,omitempty" jsonschema:"The contact's email address."`
	ExternalID      string         `json:"external_id,omitempty" jsonschema:"The contact's external ID: your own ID for the contact."`
	TriggerPosition *int           `json:"trigger_position,omitempty" jsonschema:"The position in the version's triggers, from 0, of the trigger that starts the run. Default the first trigger."`
	Data            map[string]any `json:"data,omitempty" jsonschema:"The event's data, for an event trigger only. It is converted to the types of the event's name, and the trigger's filter does not apply to a test run."`
	Sandbox         bool           `json:"sandbox,omitempty" jsonschema:"True to make each email of the run a sandbox message, which is not delivered; the other steps still act. Default false."`
}

func startAutomationTestRun(ctx context.Context, env *toolEnv, in startAutomationTestRunInput) (automationRunOutput, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return automationRunOutput{}, err
	}
	contact, err := readContactKeys(in.ContactID, in.Email, in.ExternalID)
	if err != nil {
		return automationRunOutput{}, err
	}
	var sandbox *bool
	if in.Sandbox {
		sandbox = ptr(true)
	}
	r, _, err := env.client.AutomationsAPI.TestAutomation(ctx, env.accountID, id, requests.TestAutomationRequest{
		Version:         strings.TrimSpace(in.Version),
		ContactID:       contact.contactID,
		Email:           contact.email,
		ExternalID:      contact.externalID,
		TriggerPosition: in.TriggerPosition,
		Data:            in.Data,
		Sandbox:         sandbox,
	})
	if err != nil {
		return automationRunOutput{}, err
	}
	return automationRunFrom(r), nil
}

type skipAutomationRunWaitInput struct {
	automationRunInput
	StepID string `json:"step_id" jsonschema:"The ID of the step that the test run waits in: the run's step_id in get_automation_run."`
}

func skipAutomationRunWait(ctx context.Context, env *toolEnv, in skipAutomationRunWaitInput) (confirmationOutput, error) {
	automationID, runID, err := in.ids()
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.SkipAutomationRunWait(ctx, env.accountID, automationID, runID, requests.AutomationRunSkipWaitRequest{
		StepID: strings.TrimSpace(in.StepID),
	})
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}

type sendAutomationRunEventInput struct {
	automationRunInput
	StepID string         `json:"step_id" jsonschema:"The ID of the wait_for_event step that the test run waits in: the run's step_id in get_automation_run."`
	Data   map[string]any `json:"data,omitempty" jsonschema:"The event's data. It is converted to the types of the event's name, and must pass the step's filter."`
}

func sendAutomationRunEvent(ctx context.Context, env *toolEnv, in sendAutomationRunEventInput) (confirmationOutput, error) {
	automationID, runID, err := in.ids()
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.SendAutomationRunEvent(ctx, env.accountID, automationID, runID, requests.AutomationRunEventRequest{
		StepID: strings.TrimSpace(in.StepID),
		Data:   in.Data,
	})
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}

func cancelAutomationRun(ctx context.Context, env *toolEnv, in automationRunInput) (confirmationOutput, error) {
	automationID, runID, err := in.ids()
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.AutomationsAPI.CancelAutomationRun(ctx, env.accountID, automationID, runID)
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}
