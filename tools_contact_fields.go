package ahasendmcp

import (
	"context"
	"strings"

	"github.com/AhaSend/ahasend-go/models/requests"
	"github.com/AhaSend/ahasend-go/models/responses"
)

func contactFieldsTools() []tool {
	return []tool{
		newTool(ToolInfo{
			Name:           "list_contact_fields",
			Title:          "List contact fields",
			Toolset:        ToolsetAudience,
			RequiredScopes: []string{"contact-fields:read"},
			Annotations:    annRead(),
		}, "Lists every contact field of this account, in the order the dashboard shows them, with its key, "+
			"label and type: string, number, boolean, date or timestamp. A field's key is the name a contact's "+
			"attributes use, and attributes.<key> in segment conditions. Use it before writing a contact's "+
			"attributes or a rule on one. An account has at most 100 fields, so the result has no pages.",
			listContactFields),
		newTool(ToolInfo{
			Name:           "create_contact_field",
			Title:          "Create contact field",
			Toolset:        ToolsetAudience,
			RequiredScopes: []string{"contact-fields:write"},
			Annotations:    annWrite(),
		}, "Adds a contact field to this account, so that contacts can hold values under its key in their "+
			"attributes. Use it before setting an attribute the account has no field for. A key is 1 to 50 "+
			"lower-case letters, numbers and underscores, and starts with a letter or an underscore; some keys "+
			"are reserved, and the refusal names them. type is string, number, boolean, date or timestamp: it "+
			"sets how the values are stored and how segments and automation conditions compare them. Without a "+
			"label, the key is the label. A field's key and type never change; to change the type, delete the "+
			"field and create it again. It is refused with 409 when the key or the label clashes with another "+
			"field's key or label, while a field with the key is still being removed, and when the account has "+
			"100 fields. The result is the new field.",
			createContactField),
		newTool(ToolInfo{
			Name:           "update_contact_field",
			Title:          "Update contact field",
			Toolset:        ToolsetAudience,
			RequiredScopes: []string{"contact-fields:write"},
			Annotations:    annWrite(),
		}, "Changes the label of a contact field: its name in the dashboard and in contact imports. Use it to "+
			"rename a field; the label is all that changes, since a field's key and type never change. It is "+
			"refused with 409 when the label clashes with another field's label or key. The result is the "+
			"changed field.",
			updateContactField),
		newTool(ToolInfo{
			Name:           "delete_contact_field",
			Title:          "Delete contact field",
			Toolset:        ToolsetAudience,
			RequiredScopes: []string{"contact-fields:delete"},
			Annotations:    annDestructive(),
		}, "Deletes a contact field. Its values leave every contact in the background, and its key cannot be "+
			"used for a new field until then; an email that prints the field prints nothing. A field that a "+
			"segment, an automation or a sign-up form uses cannot be deleted, and the refusal names them. Use it only when the "+
			"user asks to remove the field. The result is AhaSend's confirmation.",
			deleteContactField),
	}
}

// contactFieldKey reads the key of an existing contact field. Outer spaces are
// removed; the rest of the key is sent as given, since a field made before the
// rules of a key may break them.
func contactFieldKey(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", invalidInput("key is required: give the field's key, from list_contact_fields.")
	}
	return value, nil
}

// contactFieldOutput is one contact field.
type contactFieldOutput struct {
	Key   string `json:"key" jsonschema:"The field's name in a contact's attributes, and attributes.<key> in segment conditions. It never changes."`
	Label string `json:"label" jsonschema:"The field's name in the dashboard and in contact imports."`
	Type  string `json:"type" jsonschema:"string, number, boolean, date or timestamp: how the values are stored and compared. It never changes."`
}

func contactFieldFrom(f *responses.ContactField) contactFieldOutput {
	return contactFieldOutput{Key: f.Key, Label: f.Label, Type: f.Type}
}

type listContactFieldsOutput struct {
	Fields []contactFieldOutput `json:"fields" jsonschema:"Every contact field of the account, in the dashboard's order."`
}

func listContactFields(ctx context.Context, env *toolEnv, _ struct{}) (listContactFieldsOutput, error) {
	resp, _, err := env.client.ContactFieldsAPI.GetContactFields(ctx, env.accountID)
	if err != nil {
		return listContactFieldsOutput{}, err
	}
	out := listContactFieldsOutput{Fields: []contactFieldOutput{}}
	for i := range resp.Data {
		out.Fields = append(out.Fields, contactFieldFrom(&resp.Data[i]))
	}
	return out, nil
}

type createContactFieldInput struct {
	Key   string `json:"key" jsonschema:"The field's key, such as plan_tier: 1 to 50 lower-case letters, numbers and underscores, starting with a letter or an underscore."`
	Type  string `json:"type" jsonschema:"string, number, boolean, date or timestamp."`
	Label string `json:"label,omitempty" jsonschema:"The field's name in the dashboard and in contact imports, such as Plan tier: 1 to 50 letters, numbers, underscores and spaces. Default: the key."`
}

func createContactField(ctx context.Context, env *toolEnv, in createContactFieldInput) (contactFieldOutput, error) {
	key := strings.TrimSpace(in.Key)
	if key == "" {
		return contactFieldOutput{}, invalidInput("key is required: give the new field's key.")
	}
	f, _, err := env.client.ContactFieldsAPI.CreateContactField(ctx, env.accountID, requests.CreateContactFieldRequest{
		Key:   key,
		Label: optionalString(in.Label),
		Type:  strings.TrimSpace(in.Type),
	})
	if err != nil {
		return contactFieldOutput{}, err
	}
	return contactFieldFrom(f), nil
}

type updateContactFieldInput struct {
	Key   string `json:"key" jsonschema:"The field's key."`
	Label string `json:"label" jsonschema:"The new label: 1 to 50 letters, numbers, underscores and spaces."`
}

func updateContactField(ctx context.Context, env *toolEnv, in updateContactFieldInput) (contactFieldOutput, error) {
	key, err := contactFieldKey(in.Key)
	if err != nil {
		return contactFieldOutput{}, err
	}
	f, _, err := env.client.ContactFieldsAPI.UpdateContactField(ctx, env.accountID, key, requests.UpdateContactFieldRequest{
		Label: in.Label,
	})
	if err != nil {
		return contactFieldOutput{}, err
	}
	return contactFieldFrom(f), nil
}

type contactFieldKeyInput struct {
	Key string `json:"key" jsonschema:"The field's key."`
}

func deleteContactField(ctx context.Context, env *toolEnv, in contactFieldKeyInput) (confirmationOutput, error) {
	key, err := contactFieldKey(in.Key)
	if err != nil {
		return confirmationOutput{}, err
	}
	resp, _, err := env.client.ContactFieldsAPI.DeleteContactField(ctx, env.accountID, key)
	if err != nil {
		return confirmationOutput{}, err
	}
	return confirmationOutput{Message: resp.Message}, nil
}
