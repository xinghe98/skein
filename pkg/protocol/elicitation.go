package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	maxElicitationQuestions = 8
	elicitationOtherConst   = "other"
)

var (
	elicitationOtherSuffixes = []string{"__other", "_custom", "_other"}
	errUnsupportedForm       = errors.New("unsupported elicitation form schema")
)

type elicitationOneOfEntry struct {
	Const       string `json:"const"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

type elicitationItemsSchema struct {
	Enum  []string                `json:"enum,omitempty"`
	AnyOf []elicitationOneOfEntry `json:"anyOf,omitempty"`
}

type elicitationProperty struct {
	Type        string                  `json:"type"`
	Title       string                  `json:"title,omitempty"`
	Description string                  `json:"description,omitempty"`
	Format      string                  `json:"format,omitempty"`
	Default     any                     `json:"default,omitempty"`
	MinLength   *int                    `json:"minLength,omitempty"`
	Enum        []string                `json:"enum,omitempty"`
	OneOf       []elicitationOneOfEntry `json:"oneOf,omitempty"`
	Items       *elicitationItemsSchema `json:"items,omitempty"`
}

type elicitationChoice struct {
	Value       string
	Label       string
	Description string
}

type parsedElicitationField struct {
	Key            string
	OtherKey       string
	HasOtherConst  bool
	Prop           elicitationProperty
	Choices        []elicitationChoice
	WriteIn        bool
	Question       QuestionPrompt
}

// ParsedElicitationForm holds the structured questions converted from an ACP/MCP
// JSON Schema elicitation form and maps submitted QuestionAnswers back to typed
// schema content values.
type ParsedElicitationForm struct {
	Message        string
	Questions      []QuestionPrompt
	fields         []parsedElicitationField
	overflowKeys   []string
	otherKeyByBase map[string]string
	otherConstSet  map[string]bool
	allProps       map[string]elicitationProperty
}

// ParseElicitationForm converts an ACP/MCP `requestedSchema` JSON object into
// interactive QuestionPrompts while pairing sibling `*_other` / `*_custom` fields.
func ParseElicitationForm(message string, schemaRaw json.RawMessage, allowWriteIns bool) (*ParsedElicitationForm, error) {
	trimmed := bytes.TrimSpace(schemaRaw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, errUnsupportedForm
	}

	var envelope struct {
		Properties json.RawMessage `json:"properties"`
		Required   []string        `json:"required"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("%w: %v", errUnsupportedForm, err)
	}
	orderedKeys, props, err := decodeOrderedProperties(envelope.Properties)
	if err != nil || len(orderedKeys) == 0 {
		return nil, errUnsupportedForm
	}

	requiredSet := make(map[string]bool, len(envelope.Required))
	for _, r := range envelope.Required {
		requiredSet[r] = true
	}

	isPlainOptionalString := func(key string) bool {
		p, ok := props[key]
		if !ok {
			return false
		}
		return p.Type == "string" && len(p.Enum) == 0 && len(p.OneOf) == 0 && p.Format == "" && !requiredSet[key]
	}

	otherKeyByBase := make(map[string]string)
	otherConstSet := make(map[string]bool)
	consumedOther := make(map[string]bool)

	for _, key := range orderedKeys {
		p := props[key]
		oneOf := propertyOneOf(p)
		hasOtherConst := false
		for _, entry := range oneOf {
			if entry.Const == elicitationOtherConst {
				hasOtherConst = true
				break
			}
		}
		if hasOtherConst && isPlainOptionalString(key+"_other") {
			otherKeyByBase[key] = key + "_other"
			otherConstSet[key] = true
			consumedOther[key+"_other"] = true
			continue
		}
		if requiredSet[key] || (p.Type != "string" && p.Type != "array") {
			continue
		}
		if len(p.Enum) == 0 && len(p.OneOf) == 0 && p.Type != "array" {
			continue
		}
		for _, suffix := range elicitationOtherSuffixes {
			cand := key + suffix
			if isPlainOptionalString(cand) {
				otherKeyByBase[key] = cand
				consumedOther[cand] = true
				break
			}
		}
	}

	primaryKeys := make([]string, 0, len(orderedKeys))
	for _, k := range orderedKeys {
		if !consumedOther[k] {
			primaryKeys = append(primaryKeys, k)
		}
	}
	if len(primaryKeys) == 0 {
		return nil, errUnsupportedForm
	}

	shownKeys := primaryKeys
	var overflowKeys []string
	if len(primaryKeys) > maxElicitationQuestions {
		shownKeys = primaryKeys[:maxElicitationQuestions]
		overflowKeys = primaryKeys[maxElicitationQuestions:]
	}

	fields := make([]parsedElicitationField, 0, len(shownKeys))
	questions := make([]QuestionPrompt, 0, len(shownKeys))
	msg := strings.TrimSpace(message)

	for idx, key := range shownKeys {
		p := props[key]
		otherKey := otherKeyByBase[key]
		hasOtherConst := otherConstSet[key]

		choices, cErr := extractElicitationChoices(p, otherKey != "", hasOtherConst)
		if cErr != nil {
			return nil, cErr
		}
		writeIn := allowWriteIns && p.Type != "boolean" && len(choices) > 0
		qID := fmt.Sprintf("q%d", idx+1)

		var promptParts []string
		seenPart := make(map[string]bool)
		addPart := func(s string) {
			s = strings.TrimSpace(s)
			if s != "" && !seenPart[s] {
				seenPart[s] = true
				promptParts = append(promptParts, s)
			}
		}
		if msg != "" && (idx == 0 || (strings.TrimSpace(p.Title) == "" && strings.TrimSpace(p.Description) == "")) {
			addPart(msg)
		}
		addPart(p.Title)
		addPart(p.Description)
		if len(promptParts) == 0 {
			promptParts = append(promptParts, key)
		}

		defaultStr := formatDefaultScalar(p.Default)
		opts := make([]QuestionOption, 0, len(choices))
		for oi, ch := range choices {
			label := ch.Label
			if defaultStr != "" && ch.Value == defaultStr {
				label = label + " (Recommended)"
			}
			opts = append(opts, QuestionOption{
				ID:          fmt.Sprintf("o%d", oi+1),
				Label:       label,
				Description: ch.Description,
			})
		}

		q := QuestionPrompt{
			ID:          qID,
			Header:      strings.TrimSpace(p.Title),
			Question:    strings.Join(promptParts, "\n\n"),
			MultiSelect: p.Type == "array",
			Options:     opts,
			AllowOther:  len(choices) == 0 || otherKey != "" || writeIn,
			Skippable:   !requiredSet[key],
			Placeholder: strings.TrimSpace(p.Description),
		}
		if len(choices) == 0 {
			if def, ok := p.Default.(string); ok {
				q.InitialValue = def
				q.Multiline = true
			}
		}

		fields = append(fields, parsedElicitationField{
			Key:           key,
			OtherKey:      otherKey,
			HasOtherConst: hasOtherConst,
			Prop:          p,
			Choices:       choices,
			WriteIn:       writeIn,
			Question:      q,
		})
		questions = append(questions, q)
	}

	return &ParsedElicitationForm{
		Message:        msg,
		Questions:      questions,
		fields:         fields,
		overflowKeys:   overflowKeys,
		otherKeyByBase: otherKeyByBase,
		otherConstSet:  otherConstSet,
		allProps:       props,
	}, nil
}

// BuildContent maps user QuestionAnswers back into a typed JSON object matching the
// original elicitation schema (strings, booleans, numbers, integers, string arrays).
func (f *ParsedElicitationForm) BuildContent(answers []QuestionAnswer) (map[string]any, error) {
	if f == nil {
		return nil, errUnsupportedForm
	}
	byID := make(map[string]QuestionAnswer, len(answers))
	for _, a := range answers {
		byID[strings.TrimSpace(a.QuestionID)] = a
	}

	content := make(map[string]any, len(f.fields))
	for _, field := range f.fields {
		ans, hasAns := byID[field.Question.ID]
		if !hasAns {
			if !field.Question.Skippable {
				return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
			}
			continue
		}
		trimmedOther := strings.TrimSpace(ans.Other)
		hasChoice := len(ans.OptionIDs) > 0
		if !hasChoice && trimmedOther == "" {
			if len(field.Choices) == 0 && !field.Question.Skippable {
				// Allow empty string only when non-numeric and minLength == 0.
				if isNumericType(field.Prop.Type) || (field.Prop.MinLength != nil && *field.Prop.MinLength > 0) {
					return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
				}
				content[field.Key] = ""
			}
			continue
		}

		if len(field.Choices) == 0 {
			content[field.Key] = parseTypedScalar(field.Prop.Type, ans.Other)
			continue
		}

		optIndex := make(map[string]string, len(field.Question.Options))
		for i, o := range field.Question.Options {
			if i < len(field.Choices) {
				optIndex[o.ID] = field.Choices[i].Value
			}
		}

		selectedVals := make([]string, 0, len(ans.OptionIDs)+1)
		for _, oid := range ans.OptionIDs {
			if val, ok := optIndex[oid]; ok {
				selectedVals = append(selectedVals, val)
			}
		}
		if field.HasOtherConst && trimmedOther != "" {
			selectedVals = append(selectedVals, elicitationOtherConst)
		} else if field.WriteIn && trimmedOther != "" && field.OtherKey == "" {
			selectedVals = append(selectedVals, trimmedOther)
		}

		if field.Question.MultiSelect {
			content[field.Key] = selectedVals
		} else if len(selectedVals) > 0 {
			if field.Prop.Type == "boolean" {
				content[field.Key] = selectedVals[0] == "true"
			} else {
				content[field.Key] = selectedVals[0]
			}
		}
		if field.OtherKey != "" && trimmedOther != "" {
			content[field.OtherKey] = trimmedOther
		}
	}

	overflowMsg := fmt.Sprintf("Not shown to the user: Skein shows at most %d questions at once. Ask again.", maxElicitationQuestions)
	for _, key := range f.overflowKeys {
		if otherKey := f.otherKeyByBase[key]; otherKey != "" {
			content[otherKey] = overflowMsg
			if f.otherConstSet[key] {
				if f.allProps[key].Type == "array" {
					content[key] = []string{elicitationOtherConst}
				} else {
					content[key] = elicitationOtherConst
				}
			}
		} else if p := f.allProps[key]; p.Type == "string" && len(p.Enum) == 0 && len(p.OneOf) == 0 {
			content[key] = overflowMsg
		}
	}

	return content, nil
}

func decodeOrderedProperties(raw json.RawMessage) ([]string, map[string]elicitationProperty, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, nil, errUnsupportedForm
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, nil, errUnsupportedForm
	}
	var keys []string
	props := make(map[string]elicitationProperty)
	for dec.More() {
		kTok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := kTok.(string)
		if !ok {
			return nil, nil, errUnsupportedForm
		}
		var prop elicitationProperty
		if err := dec.Decode(&prop); err != nil {
			return nil, nil, err
		}
		switch prop.Type {
		case "string", "boolean", "array", "number", "integer":
		default:
			return nil, nil, errUnsupportedForm
		}
		keys = append(keys, key)
		props[key] = prop
	}
	return keys, props, nil
}

func propertyOneOf(p elicitationProperty) []elicitationOneOfEntry {
	if p.Type == "boolean" {
		return nil
	}
	if p.Type == "array" && p.Items != nil {
		return p.Items.AnyOf
	}
	return p.OneOf
}

func extractElicitationChoices(p elicitationProperty, hasOtherField, stripOtherConst bool) ([]elicitationChoice, error) {
	if p.Type == "boolean" {
		return []elicitationChoice{
			{Value: "true", Label: "Yes"},
			{Value: "false", Label: "No"},
		}, nil
	}
	oneOf := propertyOneOf(p)
	if len(oneOf) > 0 {
		out := make([]elicitationChoice, 0, len(oneOf))
		for _, entry := range oneOf {
			if stripOtherConst && entry.Const == elicitationOtherConst {
				continue
			}
			label := strings.TrimSpace(entry.Title)
			if label == "" {
				label = entry.Const
			}
			out = append(out, elicitationChoice{
				Value:       entry.Const,
				Label:       label,
				Description: strings.TrimSpace(entry.Description),
			})
		}
		if len(out) == 0 && !hasOtherField {
			return nil, errUnsupportedForm
		}
		return out, nil
	}

	var enumVals []string
	if p.Type == "array" {
		if p.Items == nil || len(p.Items.Enum) == 0 {
			return nil, errUnsupportedForm
		}
		enumVals = p.Items.Enum
	} else if len(p.Enum) > 0 {
		enumVals = p.Enum
	}
	if len(enumVals) > 0 {
		out := make([]elicitationChoice, 0, len(enumVals))
		for _, v := range enumVals {
			out = append(out, elicitationChoice{Value: v, Label: v})
		}
		return out, nil
	}
	return nil, nil
}

func isNumericType(typ string) bool {
	return typ == "number" || typ == "integer"
}

func parseTypedScalar(typ, raw string) any {
	if !isNumericType(typ) {
		return raw
	}
	trimmed := strings.TrimSpace(raw)
	if typ == "integer" {
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return n
		}
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		if typ == "integer" && math.Trunc(f) == f {
			return int64(f)
		}
		return f
	}
	return raw
}

func formatDefaultScalar(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case bool:
		if x {
			return "true"
		}
		return "false"
	default:
		return ""
	}
}
