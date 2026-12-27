package channel

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Rule selects groups within a single channel.
type Rule struct {
	Action   string `json:"action"`
	Field    string `json:"field"`
	Operator string `json:"operator"`
	Value    string `json:"value"`
}
type Rules []Rule

func (rules Rules) validate() error {
	if len(rules) > 100 {
		return errors.New("at most 100 channel rules")
	}
	include := false
	for _, r := range rules {
		if r.Action != "include" && r.Action != "exclude" {
			return errors.New("invalid rule action")
		}
		include = include || r.Action == "include"
		if strings.TrimSpace(r.Value) == "" || !utf8.ValidString(r.Value) || len(r.Value) > 512 {
			return errors.New("invalid rule value")
		}
		switch r.Field {
		case "chat_name", "chat_id":
			switch r.Operator {
			case "eq", "starts_with", "ends_with", "contains":
			default:
				return errors.New("invalid rule operator")
			}
		case "chat_type":
			if r.Operator != "eq" || r.Value != "group" {
				return errors.New("only group chats are supported")
			}
		default:
			return errors.New("invalid rule field")
		}
	}
	if len(rules) > 0 && !include {
		return errors.New("at least one include rule is required")
	}
	return nil
}

type decision int

const (
	excluded decision = iota
	included
	needName
)

// A missing name must not bypass an exclusion. A definitive ID exclusion
// can also save a metadata lookup on platforms that send only an ID.
func (rules Rules) match(chatType, id, name string) decision {
	if chatType != "group" || id == "" {
		return excluded
	}
	var positive, unknownInclude, unknownExclude bool
	for _, rule := range rules {
		var value string
		switch rule.Field {
		case "chat_type":
			value = chatType
		case "chat_id":
			value = id
		case "chat_name":
			if name == "" {
				unknownExclude = unknownExclude || rule.Action == "exclude"
				unknownInclude = unknownInclude || rule.Action == "include"
				continue
			}
			value = name
		}
		var match bool
		switch rule.Operator {
		case "eq":
			match = value == rule.Value
		case "starts_with":
			match = strings.HasPrefix(value, rule.Value)
		case "ends_with":
			match = strings.HasSuffix(value, rule.Value)
		case "contains":
			match = strings.Contains(value, rule.Value)
		}
		if match {
			if rule.Action == "exclude" {
				return excluded
			}
			positive = true
		}
	}
	if !positive && !unknownInclude {
		return excluded
	}
	if unknownExclude || !positive {
		return needName
	}
	return included
}
