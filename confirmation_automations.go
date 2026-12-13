package ahasendmcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/AhaSend/ahasend-go/api"
	"github.com/AhaSend/ahasend-go/models/common"
	"github.com/AhaSend/ahasend-go/models/responses"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The automation tools that ask the user first.
const (
	toolPublishAutomation = "publish_automation"
	toolResumeAutomation  = "resume_automation"
)

// maxQuestionSubjects is how many email subjects the publish question lists.
const maxQuestionSubjects = 10

// automationAction is what publish_automation or resume_automation does, and
// how it asks the user.
type automationAction struct {
	tool    string
	verb    string // publish or resume
	done    string // published or resumed
	inputID string // names the form among the call's input requests
	field   string // the form's one yes/no field
	title   string // the field's title
	page    string // the dashboard page's path after the automation ID
	where   string // where on that page the user acts
}

var (
	publishAction = automationAction{
		tool: toolPublishAutomation, verb: "publish", done: "published",
		inputID: "confirm_publish", field: "publish", title: "Publish the automation",
		page: "/builder", where: "in its builder",
	}
	resumeAction = automationAction{
		tool: toolResumeAutomation, verb: "resume", done: "resumed",
		inputID: "confirm_resume", field: "resume", title: "Resume the automation",
		where: "on its report page",
	}
)

type publishAutomationInput struct {
	AutomationID string `json:"automation_id" jsonschema:"ID of the automation whose draft version to publish."`
	Revision     int64  `json:"revision" jsonschema:"The automation's revision as you read it, from get_automation, list_automations, or the result of create_automation or update_automation."`
}

type publishAutomationOutput struct {
	Published    bool               `json:"published" jsonschema:"True when AhaSend published the draft version. False when nothing was published, and while the draft version waits for its content checks."`
	Validating   bool               `json:"validating" jsonschema:"True when the draft version waits for the content checks of its emails; it is published when every email passes."`
	Message      string             `json:"message" jsonschema:"What happened, and what to do next."`
	Automation   *automationSummary `json:"automation,omitempty" jsonschema:"The automation after the publish, without definitions; missing when no publish was made."`
	DashboardURL string             `json:"dashboard_url,omitempty" jsonschema:"The automation's builder in the AhaSend dashboard, where the user can publish it, when nothing was asked."`
}

type resumeAutomationInput struct {
	AutomationID string `json:"automation_id" jsonschema:"ID of the paused or stopped automation to resume."`
}

type resumeAutomationOutput struct {
	Resumed      bool               `json:"resumed" jsonschema:"True when AhaSend resumed the automation. False when nothing was resumed."`
	Message      string             `json:"message" jsonschema:"What happened, and what to do next."`
	Automation   *automationSummary `json:"automation,omitempty" jsonschema:"The automation after the resume, without definitions; missing when nothing was resumed."`
	DashboardURL string             `json:"dashboard_url,omitempty" jsonschema:"The automation's report page in the AhaSend dashboard, where the user can resume it, when nothing was asked."`
}

// automationOutcome is what a publish or resume call did. Each tool shows it
// in its own output.
type automationOutcome struct {
	done         bool
	validating   bool
	message      string
	automation   *automationSummary
	dashboardURL string
}

func publishAutomationTool() tool {
	info := ToolInfo{
		Name:           toolPublishAutomation,
		Title:          "Publish automation",
		Toolset:        ToolsetAutomations,
		RequiredScopes: []string{"automations:write", "automations:read"},
		Annotations:    annWriteOpenWorld(),
	}
	return tool{
		info: info,
		description: "Publishes the draft version of an automation, after the user confirms: runs that start after the " +
			"publish use it, and the first publish turns the automation on, so its triggers start runs for real " +
			"contacts. The user is always asked first, in a form that shows what goes live: the automation's name " +
			"and type, what the publish does in its state, its triggers with their lists and segments, and its " +
			"emails with their subjects; nothing is published without their yes. Use it when the user wants the " +
			"draft version to go live. revision is the automation's revision as you read it, from get_automation; " +
			"when the automation changed after that read, nothing is published, and you read it again. A draft " +
			"version with problems is refused before the user is asked; get_automation lists them. A transactional " +
			"draft version, and a marketing one with no email step, is published at once. A marketing draft " +
			"version with an email step comes back validating while AhaSend checks the content of each email, and " +
			"the published version stays in use until then; when an email does not pass, get_automation shows the " +
			"draft version's check_note. A publish of a draft version that is validating starts its content checks " +
			"again, and the user is asked as for any draft version. When this client cannot show the form, nothing " +
			"is published and the result holds dashboard_url, the automation's builder in the AhaSend dashboard, " +
			"where the user can publish it. The result says whether AhaSend published the draft version or checks " +
			"its emails first, with the automation.",
		add: func(s *mcp.Server, t *mcp.Tool, env *toolEnv) {
			mcp.AddTool(s, t, func(ctx context.Context, req *mcp.CallToolRequest, in publishAutomationInput) (*mcp.CallToolResult, publishAutomationOutput, error) {
				res, out, err := publishAutomation(ctx, env, req, in)
				if err != nil {
					return nil, publishAutomationOutput{}, toolErrorFor(info, err)
				}
				return res, publishAutomationOutput{
					Published:    out.done,
					Validating:   out.validating,
					Message:      out.message,
					Automation:   out.automation,
					DashboardURL: out.dashboardURL,
				}, nil
			})
		},
	}
}

func resumeAutomationTool() tool {
	info := ToolInfo{
		Name:           toolResumeAutomation,
		Title:          "Resume automation",
		Toolset:        ToolsetAutomations,
		RequiredScopes: []string{"automations:write", "automations:read"},
		Annotations:    annWriteOpenWorld(),
	}
	return tool{
		info: info,
		description: "Resumes a paused or stopped automation, after the user confirms: its triggers start runs for " +
			"real contacts again, an event from before the resume starts no run, and the runs that a pause held go " +
			"on. The user is always asked first, in a form that shows the automation's name and type, its published " +
			"version, its triggers with their lists and segments, and its number of emails; nothing is resumed " +
			"without their yes. Use it when the user wants the automation to run again. Only a paused or stopped " +
			"automation can be resumed; any other is refused before the user is asked. When this client cannot show " +
			"the form, nothing is resumed and the result holds dashboard_url, the automation's report page in the " +
			"AhaSend dashboard, where the user can resume it. The result says whether AhaSend resumed the " +
			"automation, with the automation.",
		add: func(s *mcp.Server, t *mcp.Tool, env *toolEnv) {
			mcp.AddTool(s, t, func(ctx context.Context, req *mcp.CallToolRequest, in resumeAutomationInput) (*mcp.CallToolResult, resumeAutomationOutput, error) {
				res, out, err := resumeAutomation(ctx, env, req, in)
				if err != nil {
					return nil, resumeAutomationOutput{}, toolErrorFor(info, err)
				}
				return res, resumeAutomationOutput{
					Resumed:      out.done,
					Message:      out.message,
					Automation:   out.automation,
					DashboardURL: out.dashboardURL,
				}, nil
			})
		},
	}
}

func publishAutomation(ctx context.Context, env *toolEnv, req *mcp.CallToolRequest, in publishAutomationInput) (*mcp.CallToolResult, automationOutcome, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return nil, automationOutcome{}, err
	}
	if err := checkRevision(in.Revision); err != nil {
		return nil, automationOutcome{}, err
	}
	return confirmAutomation(ctx, env, req, automationCall{
		action: publishAction, accountID: env.accountID, automationID: id, revision: in.Revision,
	})
}

func resumeAutomation(ctx context.Context, env *toolEnv, req *mcp.CallToolRequest, in resumeAutomationInput) (*mcp.CallToolResult, automationOutcome, error) {
	id, err := parseID("automation_id", in.AutomationID)
	if err != nil {
		return nil, automationOutcome{}, err
	}
	return confirmAutomation(ctx, env, req, automationCall{action: resumeAction, accountID: env.accountID, automationID: id})
}

// automationCall is what a publish or resume call asks for.
type automationCall struct {
	action       automationAction
	accountID    uuid.UUID
	automationID uuid.UUID
	revision     int64 // the revision a publish names; 0 for a resume
}

func (c automationCall) isPublish() bool { return c.action.tool == toolPublishAutomation }

// confirmAutomation publishes or resumes an automation only on the user's yes
// to a question this server asked, carried back with the question's signed
// state, and only when the automation has not changed since. An answer that
// does not count is handled as a call without an answer, on the automation
// as it is: such a call asks the question, refuses an automation that the
// action cannot take, or, when the client cannot be asked, does nothing and
// returns the dashboard link.
func confirmAutomation(ctx context.Context, env *toolEnv, req *mcp.CallToolRequest, call automationCall) (*mcp.CallToolResult, automationOutcome, error) {
	answered := req.Params != nil && len(req.Params.InputResponses) > 0
	var current *responses.Automation
	if answered {
		var state automationConfirmState
		if unsealState(env.confirmationKey, req.Params.RequestState, time.Now(), &state) && state.isFor(call) {
			if !acceptedYes(req.Params.InputResponses[call.action.inputID], call.action.field) {
				return nil, automationOutcome{}, &toolError{
					kind:    ErrorKindDeclined,
					message: "The user did not confirm the " + call.action.verb + ", so nothing was " + call.action.done + ".",
				}
			}
			a, _, err := env.client.AutomationsAPI.GetAutomation(ctx, env.accountID, call.automationID)
			if err != nil {
				return automationReadFailure(env, call, err)
			}
			if state.matches(call, a) {
				out, err := actOnAutomation(ctx, env, call)
				return nil, out, err
			}
			// The automation changed after the question.
			current = a
		}
	}
	// The SDK asked an older client for this call and cannot ask it again
	// within the same call.
	late := answered && !answersInputRequests(req)
	return askAboutAutomation(ctx, env, req, call, current, late)
}

// askAboutAutomation reads the automation, unless the caller has, refuses one
// that the action cannot take, and returns the question as an input request
// with its signed state. late is true when the client cannot be asked again
// within the call, which then returns a message in place of the question.
func askAboutAutomation(ctx context.Context, env *toolEnv, req *mcp.CallToolRequest, call automationCall, a *responses.Automation, late bool) (*mcp.CallToolResult, automationOutcome, error) {
	if !canAsk(env, req) {
		return nil, automationDashboard(env, call, "Nothing was "+call.action.done+": this client cannot ask the "+
			"user to confirm the "+call.action.verb+"."), nil
	}
	if a == nil {
		var err error
		if a, _, err = env.client.AutomationsAPI.GetAutomation(ctx, env.accountID, call.automationID); err != nil {
			return automationReadFailure(env, call, err)
		}
	}
	if err := automationRefusal(call, a); err != nil {
		return nil, automationOutcome{}, err
	}
	if late {
		return nil, automationOutcome{
			message: "Nothing was " + call.action.done + ": the answer did not match the question (the automation " +
				"changed, or the answer was late or not valid). Call " + call.action.tool + " again to ask the user " +
				"about the automation as it is.",
		}, nil
	}

	version := a.Published
	if call.isPublish() {
		version = a.Draft
	}
	var definition *common.AutomationDefinition
	if version != nil {
		definition = version.Definition
	}
	var triggers []common.AutomationTrigger
	if definition != nil {
		triggers = definition.Triggers
	}
	names := readTriggerNames(ctx, env, triggers)

	state := newAutomationConfirmState(call, a, time.Now().Add(confirmationTTL))
	signed, err := sealState(env.confirmationKey, state)
	if err != nil {
		return nil, automationOutcome{}, err
	}
	return &mcp.CallToolResult{
		InputRequests: mcp.InputRequestMap{
			call.action.inputID: &mcp.ElicitParams{
				Mode:            "form",
				Message:         automationQuestion(call, a, version, names),
				RequestedSchema: automationConfirmSchema(call.action),
			},
		},
		RequestState: signed,
	}, automationOutcome{}, nil
}

// automationRefusal refuses, without asking, an automation that the action
// cannot take. A publish needs the revision the call names and a draft
// version without problems; a resume needs a paused or stopped automation.
func automationRefusal(call automationCall, a *responses.Automation) error {
	if !call.isPublish() {
		if a.State != common.AutomationStatePaused && a.State != common.AutomationStateStopped {
			return invalidInput("The automation is %s, and only a paused or stopped automation can be resumed, so "+
				"the user was not asked and nothing was resumed.", a.State)
		}
		return nil
	}
	if a.Revision != call.revision {
		return staleRevisionError("published", ErrorKindInvalidInput)
	}
	if a.Draft == nil {
		return invalidInput("The automation has no draft, so the user was not asked and nothing was published. " +
			"Save one with update_automation.")
	}
	problems := automationOutputFrom(a)
	if problems.ProblemsTotal == 0 && len(problems.Problems) == 0 {
		return nil
	}
	total := max(problems.ProblemsTotal, len(problems.Problems))
	var b strings.Builder
	fmt.Fprintf(&b, "The draft has %s, so the user was not asked and nothing was published. Fix them with "+
		"update_automation, then call publish_automation again:", countText(total, "problem"))
	for _, p := range problems.Problems {
		fmt.Fprintf(&b, "\n- %s: %s", p.Path, p.Message)
	}
	if more := total - len(problems.Problems); more > 0 {
		fmt.Fprintf(&b, "\n- and %d more", more)
	}
	return &toolError{kind: ErrorKindInvalidInput, message: b.String()}
}

// actOnAutomation publishes or resumes the automation after the user's yes.
// A publish names the revision the user was asked about, so a save after the
// last read is refused.
func actOnAutomation(ctx context.Context, env *toolEnv, call automationCall) (automationOutcome, error) {
	if !call.isPublish() {
		a, _, err := env.client.AutomationsAPI.ResumeAutomation(ctx, env.accountID, call.automationID)
		if err != nil {
			return automationOutcome{}, err
		}
		summary := automationSummaryFrom(a)
		return automationOutcome{
			done:       true,
			message:    "AhaSend resumed the automation. Its triggers start runs again.",
			automation: &summary,
		}, nil
	}
	a, resp, err := env.client.AutomationsAPI.PublishAutomation(ctx, env.accountID, call.automationID,
		api.WithIfMatchRevision(call.revision))
	if err != nil {
		if isPreconditionFailed(err) {
			return automationOutcome{}, staleRevisionError("published", ErrorKindAPI4xx)
		}
		return automationOutcome{}, err
	}
	summary := automationSummaryFrom(a)
	if resp != nil && resp.StatusCode == http.StatusAccepted {
		return automationOutcome{
			validating: true,
			message: "AhaSend checks the content of each email first. The draft is published when every email " +
				"passes, and the published version stays in use until then; get_automation shows the draft's " +
				"check_note when an email does not pass.",
			automation: &summary,
		}, nil
	}
	return automationOutcome{
		done:       true,
		message:    "AhaSend published the draft. Runs that start after the publish use it.",
		automation: &summary,
	}, nil
}

// automationReadFailure answers a failed read of the automation. With unknown
// scopes, a 403 means the key may not read what the question shows, so the
// user is sent to the dashboard instead.
func automationReadFailure(env *toolEnv, call automationCall, err error) (*mcp.CallToolResult, automationOutcome, error) {
	if env.scopes == nil && isForbidden(err) {
		return nil, automationDashboard(env, call, "Nothing was "+call.action.done+": this connection may not "+
			"read the automation, which the confirmation shows the user."), nil
	}
	return nil, automationOutcome{}, err
}

// automationDashboard sends the user to the automation's page in the
// dashboard, where they can take the action themselves.
func automationDashboard(env *toolEnv, call automationCall, reason string) automationOutcome {
	url := fmt.Sprintf("%s/account/%s/marketing/automations/%s%s", env.dashboardBaseURL, call.accountID,
		call.automationID, call.action.page)
	return automationOutcome{
		message: reason + " The user can " + call.action.verb + " the automation " + call.action.where +
			" in the AhaSend dashboard at dashboard_url.",
		dashboardURL: url,
	}
}

// triggerNames holds, by ID, the names of a version's lists and segments that
// the question could read.
type triggerNames struct {
	lists, segments map[string]string
}

// readTriggerNames reads the name of each list and segment that the triggers
// name, once, when the key may read it. A name that is not read is missing,
// and the question shows the ID.
func readTriggerNames(ctx context.Context, env *toolEnv, triggers []common.AutomationTrigger) triggerNames {
	names := triggerNames{lists: map[string]string{}, segments: map[string]string{}}
	tried := map[string]bool{}
	read := func(kind, raw string, into map[string]string, get func(uuid.UUID) (string, error)) {
		if tried[kind+raw] {
			return
		}
		tried[kind+raw] = true
		id, err := uuid.Parse(raw)
		if err != nil {
			return
		}
		if name, err := get(id); err == nil {
			into[raw] = name
		}
	}
	for _, t := range triggers {
		switch {
		case t.List != nil && env.mayUse(scopeListsRead):
			read("list", t.List.ListID, names.lists, func(id uuid.UUID) (string, error) {
				list, _, err := env.client.ListsAPI.GetList(ctx, env.accountID, id)
				if err != nil {
					return "", err
				}
				return list.Name, nil
			})
		case t.Segment != nil && env.mayUse(scopeSegmentsRead):
			read("segment", t.Segment.SegmentID, names.segments, func(id uuid.UUID) (string, error) {
				segment, _, err := env.client.SegmentsAPI.GetSegment(ctx, env.accountID, id)
				if err != nil {
					return "", err
				}
				return segment.Name, nil
			})
		}
	}
	return names
}

// nameText shows a list or segment by its name, or by its ID when the name
// was not read. An ID that is not one is shown as agent text.
func nameText(names map[string]string, raw string) string {
	if name, ok := names[raw]; ok {
		return userText(name)
	}
	if id, err := uuid.Parse(raw); err == nil {
		return id.String()
	}
	return userText(raw)
}

// automationQuestion is the question the user reads about the automation and
// the version that goes live: the draft version of a publish, the published
// version of a resume. Some clients show only the first lines, so the first
// line gives the action. Every value the agent can write, such as names,
// event names and subjects, is shown through userText, so it cannot add lines
// that look like part of the summary.
func automationQuestion(call automationCall, a *responses.Automation, v *responses.AutomationVersion, names triggerNames) string {
	var b strings.Builder
	name := userText(a.Name)
	switch {
	case !call.isPublish():
		fmt.Fprintf(&b, "Resume automation %s? Its triggers start runs for real contacts again.", name)
		if a.State == common.AutomationStatePaused {
			b.WriteString(" The runs that the pause held go on.")
		}
		b.WriteString("\n")
	case a.State == common.AutomationStatePaused, a.State == common.AutomationStateStopped:
		fmt.Fprintf(&b, "Publish the draft of automation %s? It stays %s: no run starts until it is resumed.\n",
			name, a.State)
	case a.State == common.AutomationStateActive && a.Published != nil:
		fmt.Fprintf(&b, "Publish the draft of automation %s? Runs that start after the publish use it; runs that "+
			"started before finish on version %d.\n", name, a.Published.Number)
	default:
		fmt.Fprintf(&b, "Publish automation %s and turn it on? Its triggers then start runs for real contacts.\n", name)
	}
	fmt.Fprintf(&b, "Type: %s\n", a.Type)

	var definition common.AutomationDefinition
	if v != nil && v.Definition != nil {
		definition = *v.Definition
	}
	if !call.isPublish() && v != nil {
		fmt.Fprintf(&b, "Version %d", v.Number)
		if v.PublishedAt != nil {
			fmt.Fprintf(&b, ", published %s", sendTimeText(*v.PublishedAt))
		}
		b.WriteString("\n")
	}

	b.WriteString("Triggers:\n")
	for _, t := range definition.Triggers {
		b.WriteString(triggerLine(t, names) + "\n")
	}

	var emails []*common.AutomationSendEmailStep
	for _, s := range definition.Steps {
		if s.SendEmail != nil {
			emails = append(emails, s.SendEmail)
		}
	}
	fmt.Fprintf(&b, "Emails: %d\n", len(emails))
	if !call.isPublish() {
		return strings.TrimSuffix(b.String(), "\n")
	}
	for _, e := range emails[:min(len(emails), maxQuestionSubjects)] {
		if e.Config != nil && e.Config.Subject != "" {
			fmt.Fprintf(&b, "- subject %s\n", userText(e.Config.Subject))
		} else {
			b.WriteString("- the template's subject\n")
		}
	}
	if more := len(emails) - maxQuestionSubjects; more > 0 {
		fmt.Fprintf(&b, "- and %d more\n", more)
	}
	if a.Type == common.AutomationTypeMarketing && len(emails) > 0 {
		b.WriteString("\nAhaSend checks the content of each email first, and publishes the draft when every email " +
			"passes.")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// triggerLine shows one trigger of the question.
func triggerLine(t common.AutomationTrigger, names triggerNames) string {
	switch {
	case t.Event != nil:
		line := "- event " + userText(t.Event.Event)
		if t.Event.Filter != nil && len(t.Event.Filter.Conditions) > 0 {
			line += ", with a filter"
		}
		return line
	case t.List != nil:
		return "- list " + nameText(names.lists, t.List.ListID) + ": " + t.List.On
	case t.Segment != nil:
		return "- segment " + nameText(names.segments, t.Segment.SegmentID) + ": " + t.Segment.On
	case t.Contact != nil:
		return "- new contact"
	}
	// A type that the SDK does not know; the API stores only types it knows.
	var unknown struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(t.Unknown, &unknown)
	return "- " + unknown.Type
}

func automationConfirmSchema(action automationAction) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			action.field: map[string]any{
				"type":        "boolean",
				"title":       action.title,
				"description": "Yes to " + action.verb + " the automation as shown, no to cancel.",
			},
		},
		"required": []string{action.field},
	}
}

// automationConfirmState is what a publish or resume question was about. It
// travels to the client and back as the signed requestState.
type automationConfirmState struct {
	Tool               string `json:"tool"`
	AccountID          string `json:"account_id"`
	AutomationID       string `json:"automation_id"`
	Revision           int64  `json:"revision,omitempty"`             // publish
	State              string `json:"state"`                          // publish and resume: the automation's state
	PublishedVersionID string `json:"published_version_id,omitempty"` // publish and resume; empty before the first publish
	UpdatedAt          string `json:"updated_at,omitempty"`           // resume
	ExpiresAt          int64  `json:"expires_at"`
}

func newAutomationConfirmState(call automationCall, a *responses.Automation, expires time.Time) automationConfirmState {
	s := automationConfirmState{
		Tool:         call.action.tool,
		AccountID:    call.accountID.String(),
		AutomationID: call.automationID.String(),
		State:        a.State,
		ExpiresAt:    expires.Unix(),
	}
	if a.Published != nil {
		s.PublishedVersionID = a.Published.ID.String()
	}
	if call.isPublish() {
		s.Revision = a.Revision
	} else {
		s.UpdatedAt = a.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	return s
}

// isFor reports whether the state is for this call: the same tool, account
// and automation, and for a publish the same revision.
func (s *automationConfirmState) isFor(call automationCall) bool {
	return s.Tool == call.action.tool &&
		s.AccountID == call.accountID.String() &&
		s.AutomationID == call.automationID.String() &&
		s.Revision == call.revision
}

// matches reports whether the automation is still the one the user was asked
// about. Pause, resume and stop change its state and leave its revision, so a
// publish compares the revision, the state and the published version, and a
// resume the state, the published version and updated_at.
func (s *automationConfirmState) matches(call automationCall, a *responses.Automation) bool {
	now := newAutomationConfirmState(call, a, time.Time{})
	return s.Revision == now.Revision &&
		s.State == now.State &&
		s.PublishedVersionID == now.PublishedVersionID &&
		s.UpdatedAt == now.UpdatedAt
}
