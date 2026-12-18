package database

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// TargetQuery is a dialect-specific projection of message routing metadata.
// It never creates a delivery record or predicts a run/input identity.
type TargetQuery struct {
	message                                                             string
	From, Key, Version, Device, Harness, Model, Dispatch, Error         string
	DispatchType, ErrorType, Uncertain, Dispatched, Pending, CreateItem string
}

func MessageTargets(db *gorm.DB, message, target string) TargetQuery {
	column := message + ".agent_targets"
	key, value := target+".key", target+".value"
	var entries string
	switch db.Dialector.Name() {
	case "postgres":
		entries = "jsonb_each(" + column + ") AS " + target
	case "mysql":
		entries = "JSON_TABLE(JSON_KEYS(" + column + "), '$[*]' COLUMNS(agent_key VARCHAR(128) PATH '$')) AS " + target
		key = target + ".agent_key"
		value = "JSON_EXTRACT(" + column + ", CONCAT('$.\"', " + key + ", '\"'))"
	default:
		entries = "json_each(" + column + ") AS " + target
	}
	t := TargetQuery{message: message, From: "v2_messages " + message + " CROSS JOIN " + entries, Key: key}
	t.Version, t.Device, t.Harness = jsonText(db, value, "agent_version_id"), jsonText(db, value, "device_id"), jsonText(db, value, "harness")
	t.Model = "COALESCE(" + jsonText(db, value, "model") + ",'')"
	t.Dispatch, t.Error = jsonText(db, value, "dispatch"), jsonText(db, value, "error")
	t.DispatchType, t.ErrorType = jsonType(db, value, "dispatch"), jsonType(db, value, "error")
	t.Uncertain = "CASE WHEN " + jsonText(db, value, "error.uncertain") + " IN ('true','1') THEN 1 ELSE 0 END"
	t.CreateItem = "COALESCE(" + jsonText(db, value, "create_item") + " IN ('true','1'),false)"
	t.Dispatched = "COALESCE(" + t.DispatchType + "='object',false)"
	accepted := "EXISTS(SELECT 1 FROM v2_run_inputs i JOIN v2_runs r ON r.id=i.run_id WHERE i.message_id=" + message + ".id AND r.agent_id=" + key + ")"
	t.Pending = "NOT " + accepted + " AND (" + t.ErrorType + " IS NULL OR " + t.Uncertain + "=1)"
	return t
}

// Column/path fragments are internal constants, never user supplied SQL.
func jsonText(db *gorm.DB, column, path string) string {
	switch db.Dialector.Name() {
	case "postgres":
		expression := column
		parts := strings.Split(path, ".")
		for i, part := range parts {
			operator := "->"
			if i == len(parts)-1 {
				operator = "->>"
			}
			expression = "(" + expression + operator + "'" + part + "')"
		}
		return expression
	case "mysql":
		return "JSON_UNQUOTE(JSON_EXTRACT(" + column + ", '$." + path + "'))"
	default:
		return "CAST(json_extract(" + column + ", '$." + path + "') AS TEXT)"
	}
}

func jsonType(db *gorm.DB, column, path string) string {
	switch db.Dialector.Name() {
	case "postgres":
		return "jsonb_typeof(" + column + "->'" + path + "')"
	case "mysql":
		return "LOWER(JSON_TYPE(JSON_EXTRACT(" + column + ", '$." + path + "')))"
	default:
		return "json_type(" + column + ", '$." + path + "')"
	}
}

// AgentHarnessMatch matches the manager or any executor in the current
// agent version. Both arguments are the same exact harness name.
func AgentHarnessMatch(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return `(manager::jsonb->>'harness'=? OR EXISTS (SELECT 1 FROM jsonb_array_elements(executors::jsonb) e WHERE e->>'harness'=?))`
	case "mysql":
		return `(JSON_UNQUOTE(JSON_EXTRACT(manager,'$.harness'))=? OR JSON_CONTAINS(executors,JSON_OBJECT('harness',?)))`
	default:
		return `(json_extract(manager,'$.harness')=? OR EXISTS (SELECT 1 FROM json_each(executors) e WHERE json_extract(e.value,'$.harness')=?))`
	}
}

// AttachmentReferences selects message attachments by their immutable ID.
func AttachmentReferences(db *gorm.DB, conversation, id string) *gorm.DB {
	q := db.Table("v2_messages m").Where("m.conversation_id=?", conversation)
	switch db.Dialector.Name() {
	case "postgres":
		return q.Joins("CROSS JOIN jsonb_array_elements(m.attachments) f(value)").Where("f.value->>'id'=?", id)
	case "mysql":
		return q.Joins("CROSS JOIN JSON_TABLE(m.attachments, '$[*]' COLUMNS(attachment_id VARCHAR(128) PATH '$.id')) f").Where("f.attachment_id=?", id)
	default:
		return q.Joins("CROSS JOIN json_each(m.attachments) f").Where("json_extract(f.value,'$.id')=?", id)
	}
}

// RunResultSummary projects the measurements used by the conversation timeline.
func RunResultSummary(db *gorm.DB) string {
	switch db.Dialector.Name() {
	case "postgres":
		return `jsonb_build_object('model', result::jsonb->'model', 'usage', result::jsonb->'usage')`
	default:
		return `JSON_OBJECT('model', JSON_EXTRACT(result, '$.model'), 'usage', JSON_EXTRACT(result, '$.usage'))`
	}
}

// Target fields may be JSON expressions. Only the expressions come from the
// dialect. Values such as IDs always go through GORM parameter binding.
func (t TargetQuery) ForDevice(id string) clause.Expression {
	return clause.Eq{Column: gorm.Expr(t.Device), Value: id}
}

func (t TargetQuery) ForAgent(id string) clause.Expression {
	return clause.Eq{Column: gorm.Expr(t.Key), Value: id}
}

func (t TargetQuery) ForVersion(id string) clause.Expression {
	return clause.Eq{Column: gorm.Expr(t.Version), Value: id}
}

func (t TargetQuery) Columns() string {
	return fmt.Sprintf(`%s.id AS message_id,%s.conversation_id,%s AS agent_id,%s AS agent_version_id,
 %s AS device_id,%s AS harness,%s AS model,%s.content,COALESCE(%s,'null') AS dispatch,COALESCE(%s,'null') AS receipt,%s AS create_item`,
		t.message, t.message, t.Key, t.Version, t.Device, t.Harness, t.Model, t.message, t.Dispatch, t.Error, t.CreateItem)
}
