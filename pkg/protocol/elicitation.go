package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxElicitationQuestions = 8
	elicitationOtherConst   = "other"
)

var (
	elicitationOtherSuffixes = []string{"_other", "__other", "_custom"}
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
	Key             string
	OtherKey        string
	HasOtherConst   bool
	OtherConstValue string
	Prop            elicitationProperty
	Choices         []elicitationChoice
	WriteIn         bool
	Question        QuestionPrompt
}

// ParsedElicitationForm holds the structured questions converted from an ACP/MCP
// JSON Schema elicitation form and maps submitted QuestionAnswers back to typed
// schema content values.
type ParsedElicitationForm struct {
	Message          string
	Questions        []QuestionPrompt
	fields           []parsedElicitationField
	overflowKeys     []string
	otherKeyByBase   map[string]string
	otherConstByBase map[string]string
	allProps         map[string]elicitationProperty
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
	otherConstByBase := make(map[string]string)
	consumedOther := make(map[string]bool)

	findCompanionOtherKey := func(base string) (string, bool) {
		for _, suffix := range elicitationOtherSuffixes {
			cand := base + suffix
			if isPlainOptionalString(cand) {
				return cand, true
			}
		}
		return "", false
	}

	for _, key := range orderedKeys {
		p := props[key]
		if otherVal, hasOther := findOtherConstValue(p); hasOther {
			if cand, ok := findCompanionOtherKey(key); ok {
				otherKeyByBase[key] = cand
				otherConstByBase[key] = otherVal
				consumedOther[cand] = true
				continue
			}
		}
		if requiredSet[key] || (p.Type != "string" && p.Type != "array") {
			continue
		}
		if len(p.Enum) == 0 && len(p.OneOf) == 0 && p.Type != "array" {
			continue
		}
		if cand, ok := findCompanionOtherKey(key); ok {
			otherKeyByBase[key] = cand
			consumedOther[cand] = true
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
		otherConstVal, hasOtherConst := otherConstByBase[key]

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

		isSecret := strings.EqualFold(strings.TrimSpace(p.Format), "password")
		q := QuestionPrompt{
			ID:          qID,
			Header:      strings.TrimSpace(p.Title),
			Question:    strings.Join(promptParts, "\n\n"),
			MultiSelect: p.Type == "array",
			Options:     opts,
			AllowOther:  len(choices) == 0 || otherKey != "" || writeIn,
			Skippable:   !requiredSet[key],
			Placeholder: strings.TrimSpace(p.Description),
			IsSecret:    isSecret,
		}
		if len(choices) == 0 {
			if defaultStr != "" {
				q.InitialValue = defaultStr
			}
			if !isSecret && !isNumericType(p.Type) &&
				(strings.Contains(defaultStr, "\n") || utf8.RuneCountInString(defaultStr) > 80 || isMultilineElicitationFormat(p.Format)) {
				q.Multiline = true
			}
		}

		fields = append(fields, parsedElicitationField{
			Key:             key,
			OtherKey:        otherKey,
			HasOtherConst:   hasOtherConst,
			OtherConstValue: otherConstVal,
			Prop:            p,
			Choices:         choices,
			WriteIn:         writeIn,
			Question:        q,
		})
		questions = append(questions, q)
	}

	return &ParsedElicitationForm{
		Message:          msg,
		Questions:        questions,
		fields:           fields,
		overflowKeys:     overflowKeys,
		otherKeyByBase:   otherKeyByBase,
		otherConstByBase: otherConstByBase,
		allProps:         props,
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
			if !field.Question.Skippable {
				if len(field.Choices) > 0 {
					return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
				}
				// Allow empty string only when non-numeric and minLength == 0.
				if isNumericType(field.Prop.Type) || (field.Prop.MinLength != nil && *field.Prop.MinLength > 0) {
					return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
				}
				content[field.Key] = ""
			}
			continue
		}

		if len(field.Choices) == 0 {
			val, err := parseTypedScalar(field.Prop.Type, ans.Other)
			if err != nil {
				return nil, fmt.Errorf("invalid answer for %s: %w", field.Question.ID, err)
			}
			content[field.Key] = val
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

		otherConst := field.OtherConstValue
		if otherConst == "" {
			otherConst = elicitationOtherConst
		}

		if field.Question.MultiSelect {
			if field.HasOtherConst && trimmedOther != "" {
				if !sliceContainsString(selectedVals, otherConst) {
					selectedVals = append(selectedVals, otherConst)
				}
			} else if field.WriteIn && trimmedOther != "" && field.OtherKey == "" {
				if !sliceContainsString(selectedVals, trimmedOther) {
					selectedVals = append(selectedVals, trimmedOther)
				}
			}
			if len(selectedVals) == 0 && (field.OtherKey == "" || trimmedOther == "") {
				if !field.Question.Skippable {
					return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
				}
				continue
			}
			if len(selectedVals) > 0 {
				content[field.Key] = selectedVals
			}
		} else {
			if trimmedOther != "" {
				switch {
				case field.OtherKey != "" && field.HasOtherConst:
					content[field.Key] = otherConst
				case field.OtherKey != "":
					if len(selectedVals) > 0 {
						content[field.Key] = selectedVals[0]
					}
				case field.WriteIn || field.Question.AllowOther:
					content[field.Key] = trimmedOther
				case len(selectedVals) > 0:
					if field.Prop.Type == "boolean" {
						content[field.Key] = selectedVals[0] == "true"
					} else {
						content[field.Key] = selectedVals[0]
					}
				}
			} else if len(selectedVals) > 0 {
				if field.Prop.Type == "boolean" {
					content[field.Key] = selectedVals[0] == "true"
				} else {
					content[field.Key] = selectedVals[0]
				}
			} else if !field.Question.Skippable {
				return nil, fmt.Errorf("missing required answer for %s", field.Question.ID)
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
			if otherConstVal, ok := f.otherConstByBase[key]; ok {
				if f.allProps[key].Type == "array" {
					content[key] = []string{otherConstVal}
				} else {
					content[key] = otherConstVal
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

func propertyEnum(p elicitationProperty) []string {
	if p.Type == "boolean" {
		return nil
	}
	if p.Type == "array" && p.Items != nil {
		return p.Items.Enum
	}
	return p.Enum
}

func findOtherConstValue(p elicitationProperty) (string, bool) {
	for _, entry := range propertyOneOf(p) {
		if strings.EqualFold(strings.TrimSpace(entry.Const), elicitationOtherConst) {
			return entry.Const, true
		}
	}
	for _, v := range propertyEnum(p) {
		if strings.EqualFold(strings.TrimSpace(v), elicitationOtherConst) {
			return v, true
		}
	}
	return "", false
}

func isMultilineElicitationFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "multiline", "textarea", "markdown":
		return true
	default:
		return false
	}
}

func sliceContainsString(xs []string, target string) bool {
	for _, x := range xs {
		if x == target {
			return true
		}
	}
	return false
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
			if stripOtherConst && strings.EqualFold(strings.TrimSpace(entry.Const), elicitationOtherConst) {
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
			if stripOtherConst && strings.EqualFold(strings.TrimSpace(v), elicitationOtherConst) {
				continue
			}
			out = append(out, elicitationChoice{Value: v, Label: v})
		}
		if len(out) == 0 && !hasOtherField {
			return nil, errUnsupportedForm
		}
		return out, nil
	}
	return nil, nil
}

func isNumericType(typ string) bool {
	return typ == "number" || typ == "integer"
}

func parseTypedScalar(typ, raw string) (any, error) {
	if !isNumericType(typ) {
		return raw, nil
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("invalid %s value %q", typ, raw)
	}
	if typ == "integer" {
		if n, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
			return n, nil
		}
		if f, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) &&
			math.Trunc(f) == f && f >= -9223372036854775808.0 && f < 9223372036854775808.0 {
			return int64(f), nil
		}
		return nil, fmt.Errorf("invalid integer value %q", raw)
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f, nil
	}
	return nil, fmt.Errorf("invalid number value %q", raw)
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
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return ""
		}
		if math.Trunc(x) == x && x >= -9223372036854775808.0 && x < 9223372036854775808.0 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	default:
		return ""
	}
}
