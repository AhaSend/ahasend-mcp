package ahasendmcp

import (
	"context"
	"strings"
	"time"

	"github.com/AhaSend/ahasend-go/api"
	"github.com/AhaSend/ahasend-go/models/common"
	"github.com/AhaSend/ahasend-go/models/requests"
	"github.com/AhaSend/ahasend-go/models/responses"
)

// eventNotDispatchedMessage is the message of a sent event that AhaSend
// stored without dispatch.
const eventNotDispatchedMessage = "AhaSend stored the event and started, woke and ended no run, because it " +
	"happened more than 72 hours ago."

func eventsTools() []tool {
	return []tool{
		newTool(ToolInfo{
			Name:           "send_event",
			Title:          "Send event",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:send"},
			Annotations:    annWriteOpenWorld(),
		}, "Sends a custom event of one contact, such as order.paid. It starts, wakes or ends the runs of the "+
			"automations that listen for it, so it can send email. Use it when the user asks to record something "+
			"that a contact did; to test one automation, start_automation_test_run is the safer tool. Name the "+
			"contact by contact_id, or by email, external_id or both. An external_id that the account has names "+
			"its contact, also when the email is new; an email that the account lacks makes the contact only "+
			"when the external_id names none. An event never changes a contact that exists. When the event's "+
			"name is saved with types (save_event_name), the data is stored as those types, and a value that does "+
			"not fit is refused. An event that happened more than 72 hours ago (occurred_at) is stored and starts, "+
			"wakes and ends no run (dispatched false), which is how past events load. A refused event stores "+
			"nothing. The result holds the event's ID, its contact's ID and dispatched, with a message when "+
			"dispatched is false.",
			sendEvent),
		newTool(ToolInfo{
			Name:           "list_events",
			Title:          "List events",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:read", "contacts:read"},
			Annotations:    annRead(),
		}, "Lists the stored events of a contact, of an event name, or of both, newest received first. Name the "+
			"contact by one of contact_id, email and external_id, and the name by event. Use it to see what a "+
			"contact did, or which contacts sent an event, and to find an event_id for simulate_automation. "+
			"Events are kept 180 days. A read that takes too long fails; a narrower from_time and to_time helps. "+
			contactStrangerNote+" The result holds one page and a next_cursor for the page after it.",
			listEvents),
		newTool(ToolInfo{
			Name:           "list_event_names",
			Title:          "List event names",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:read"},
			Annotations:    annRead(),
		}, "Lists the custom event names of this account: the names that it has stored events of and the names "+
			"that save_event_name saved, each with the types of its data's fields and the day of its last event. "+
			"Use it before writing an event trigger, a filter or a send_event, to use the names and fields that "+
			"exist. An account has at most 500 names, so the result has no pages.",
			listEventNames),
		newTool(ToolInfo{
			Name:           "get_event_name",
			Title:          "Get event name",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:read"},
			Annotations:    annRead(),
		}, "Returns one custom event name with the types of its data's fields and the day of its last event. "+
			"Use it to check a name's types before sending events of it or writing conditions on its data.",
			getEventName),
		newTool(ToolInfo{
			Name:           "save_event_name",
			Title:          "Save event name",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:write"},
			Annotations:    annWriteIdempotent(),
		}, "Saves an event name with the types of its data's fields: string, number, boolean or date. Use it "+
			"before the first event of a name, or later, so that each typed field is stored and compared as its "+
			"type. The types replace all the name's types, and without fields the name is saved without types. "+
			"They hold for the events after the save; stored events and the data of runs stay as they are. The "+
			"result is the saved name.",
			saveEventName),
		newTool(ToolInfo{
			Name:           "delete_event_name",
			Title:          "Delete event name",
			Toolset:        ToolsetAutomations,
			RequiredScopes: []string{"events:delete"},
			Annotations:    annDestructive(),
		}, "Deletes an event name that has no last_event_on: a saved name that has had no event, or whose last "+
			"event is no longer kept. A name with a last event is refused with 409, and the refusal says why and "+
			"when it can go. Automations that name the event do not change. Use it only when the user asks to "+
			"remove the name. The result is AhaSend's confirmation.",
			deleteEventName),
	}
}

// eventName reads the name of an event name in a path.
func eventName(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalidInput("name is required: give the event name, such as order.created.")
	}
	return value, nil
}

type sendEventInput struct {
	Event      string         `json:"event" jsonschema:"The event's name, such as order.paid: 1 to 100 letters, digits, dots, underscores, colons and hyphens, starting with a letter or a digit. It cannot start with any of \"contact.\", \"segment.\", \"message.\", \"domain.\" and \"suppression.\", which start AhaSend's own events. A value that changes from event to event, such as an order ID, belongs in data. An account has at most 500 names."`
	ContactID  string         `json:"contact_id,omitempty" jsonschema:"The contact's ID. It names the contact alone, without email and external_id."`
	Email      string         `json:"email,omitempty" jsonschema:"The contact's email address. An address that the account does not have makes the contact, unless external_id names one."`
	ExternalID string         `json:"external_id,omitempty" jsonschema:"Your own ID for the contact. One that the account has names its contact, also when the email is new, and nothing is made; one that the account does not have needs an email too, to make the contact with it. An email and an external_id of two different contacts are refused."`
	Data       map[string]any `json:"data,omitempty" jsonschema:"The event's data, a JSON object that filters, conditions and emails read as event.data and trigger.data."`
	OccurredAt *time.Time     `json:"occurred_at,omitempty" jsonschema:"RFC 3339 time when the event happened, at most 5 minutes ahead. Default now. An event that happened more than 72 hours ago starts, wakes and ends no run."`
}

type sendEventOutput struct {
	ID         string `json:"id" jsonschema:"The stored event's ID, which simulate_automation takes as event_id."`
	ContactID  string `json:"contact_id" jsonschema:"The event's contact, which the event made when the account did not have it."`
	Dispatched bool   `json:"dispatched" jsonschema:"True when the event went to the automations that listen for it; false for an event that happened more than 72 hours ago, which is stored only."`
	Message    string `json:"message,omitempty" jsonschema:"Why the event started, woke and ended no run; missing when dispatched is true."`
}

func sendEvent(ctx context.Context, env *toolEnv, in sendEventInput) (sendEventOutput, error) {
	contact, err := readContactKeys(in.ContactID, in.Email, in.ExternalID)
	if err != nil {
		return sendEventOutput{}, err
	}
	resp, _, err := env.client.EventsAPI.SendEvent(ctx, env.accountID, requests.SendEventRequest{
		Event:      strings.TrimSpace(in.Event),
		ContactID:  contact.contactID,
		Email:      contact.email,
		ExternalID: contact.externalID,
		Data:       in.Data,
		OccurredAt: in.OccurredAt,
	})
	if err != nil {
		return sendEventOutput{}, err
	}
	out := sendEventOutput{ID: resp.ID.String(), ContactID: resp.ContactID.String(), Dispatched: resp.Dispatched}
	if !resp.Dispatched {
		out.Message = eventNotDispatchedMessage
	}
	return out, nil
}

type listEventsInput struct {
	pageInput
	ContactID  string     `json:"contact_id,omitempty" jsonschema:"The contact's ID. Name the contact by one of contact_id, email and external_id."`
	Email      string     `json:"email,omitempty" jsonschema:"The contact's email address."`
	ExternalID string     `json:"external_id,omitempty" jsonschema:"Your own ID for the contact."`
	Event      string     `json:"event,omitempty" jsonschema:"The event name, such as order.paid. Give a contact, an event name or both."`
	FromTime   *time.Time `json:"from_time,omitempty" jsonschema:"RFC 3339 earliest time that AhaSend received an event, included."`
	ToTime     *time.Time `json:"to_time,omitempty" jsonschema:"RFC 3339 latest time that AhaSend received an event, included."`
}

// eventOutput is one stored event.
type eventOutput struct {
	ID         string         `json:"id" jsonschema:"Event ID."`
	Event      string         `json:"event" jsonschema:"The event's name."`
	ContactID  string         `json:"contact_id" jsonschema:"The event's contact."`
	Source     string         `json:"source" jsonschema:"api: a custom event, sent with send_event or the API; system: one of AhaSend's own contact events, such as contact.created, which an account with an automation stores."`
	OccurredAt time.Time      `json:"occurred_at" jsonschema:"When the event happened."`
	ReceivedAt time.Time      `json:"received_at" jsonschema:"When AhaSend received the event."`
	Data       map[string]any `json:"data,omitempty" jsonschema:"The event's data; missing when it has none."`
}

type eventsOutput struct {
	Events []eventOutput `json:"events" jsonschema:"This page's events, newest received first."`
	pageOutput
}

func listEvents(ctx context.Context, env *toolEnv, in listEventsInput) (eventsOutput, error) {
	contact, err := readContactKeys(in.ContactID, in.Email, in.ExternalID)
	if err != nil {
		return eventsOutput{}, err
	}
	page, err := in.params()
	if err != nil {
		return eventsOutput{}, err
	}
	resp, _, err := env.client.EventsAPI.GetEvents(ctx, env.accountID, requests.GetEventsParams{
		ContactID:  contact.contactID,
		Email:      contact.email,
		ExternalID: contact.externalID,
		Event:      optionalString(strings.TrimSpace(in.Event)),
		FromTime:   in.FromTime,
		ToTime:     in.ToTime,
		Limit:      page.Limit,
		After:      page.After,
	}, api.WithRetry(api.RetryConfig{Enabled: false}))
	if err != nil {
		if isUnavailable(err) {
			return eventsOutput{}, slowReadError("AhaSend could not read the events in time. Narrow from_time and " +
				"to_time, and call again.")
		}
		return eventsOutput{}, err
	}
	out := eventsOutput{Events: []eventOutput{}, pageOutput: contactPageOutputFrom(resp.Pagination)}
	for _, e := range resp.Data {
		out.Events = append(out.Events, eventOutput{
			ID:         e.ID.String(),
			Event:      e.Event,
			ContactID:  e.ContactID.String(),
			Source:     e.Source,
			OccurredAt: e.OccurredAt,
			ReceivedAt: e.ReceivedAt,
			Data:       e.Data,
		})
	}
	return out, nil
}

// eventNameOutput is one custom event name.
type eventNameOutput struct {
	Name        string            `json:"name" jsonschema:"The event name, such as order.created."`
	Fields      map[string]string `json:"fields,omitempty" jsonschema:"The types of the data's fields, by field name: string, number, boolean or date. Missing when the name has no types."`
	LastEventOn string            `json:"last_event_on,omitempty" jsonschema:"The day, in UTC, of the name's last event, such as 2026-12-08. Missing for a saved name that has had no event, or whose last event is no longer kept."`
}

func eventNameFrom(n *responses.EventName) eventNameOutput {
	return eventNameOutput{Name: n.Name, Fields: n.Fields, LastEventOn: deref(n.LastEventOn)}
}

type eventNamesOutput struct {
	Names []eventNameOutput `json:"names" jsonschema:"Every custom event name of the account, by name."`
}

func listEventNames(ctx context.Context, env *toolEnv, _ struct{}) (eventNamesOutput, error) {
	resp, _, err := env.client.EventsAPI.GetEventNames(ctx, env.accountID)
	if err != nil {
		return eventNamesOutput{}, err
	}
	out := eventNamesOutput{Names: []eventNameOutput{}}
	for i := range resp.Data {
		out.Names = append(out.Names, eventNameFrom(&resp.Data[i]))
	}
	return out, nil
}

type eventNameInput struct {
	Name string `json:"name" jsonschema:"The event name, such as order.created."`
}

func getEventName(ctx context.Context, env *toolEnv, in eventNameInput) (eventNameOutput, error) {
	name, err := eventName(in.Name)
	if err != nil {
		return eventNameOutput{}, err
	}
	n, _, err := env.client.EventsAPI.GetEventName(ctx, env.accountID, name)
	if err != nil {
		return eventNameOutput{}, err
	}
	return eventNameFrom(n), nil
}

type saveEventNameInput struct {
	Name   string            `json:"name" jsonschema:"The event name, such as order.created, by the rules of the event of send_event."`
	Fields map[string]string `json:"fields,omitempty" jsonschema:"The types of the data's fields by field name, such as {\"total\": \"number\", \"paid_at\": \"date\"}; a field is a key of the data itself, not of an object in it, and at most 50 fields have a type. string takes text, a number, true or false; number takes a number, or text that is a number, such as \"12.50\"; boolean takes true, false, 1 or 0, also as text; date takes a date such as 2026-12-08, or an RFC 3339 time with its offset, stored in UTC. Without fields the name is saved without types."`
}

func saveEventName(ctx context.Context, env *toolEnv, in saveEventNameInput) (eventNameOutput, error) {
	name, err := eventName(in.Name)
	if err != nil {
		return eventNameOutput{}, err
	}
	n, _, err := env.client.EventsAPI.SaveEventName(ctx, env.accountID, name, requests.SaveEventNameRequest{
		Fields: common.EventNameFields(in.Fields),
	})
	if err != nil {
		return eventNameOutput{}, err
	}
	return eventNameFrom(n), nil
}

func deleteEventName(ctx context.Context, env *toolEnv, in eventNameInput) (confirmationOutput, error) {
	name, err := eventName(in.Name)
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.EventsAPI.DeleteEventName(ctx, env.accountID, name)
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}
