package document

import (
	"encoding/json"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

// MarshalJSON preserves Pydantic's union-specific defaults in historical operation fingerprints.
func (op Operation) MarshalJSON() ([]byte, error) {
	switch op.Action {
	case "split":
		return json.Marshal(struct {
			Action string `json:"action"`
			ID     string `json:"id"`
			NewID  string `json:"new_id"`
			At     int64  `json:"at_ms"`
		}{op.Action, op.ID, op.NewID, op.At})
	case "merge_next":
		return json.Marshal(struct {
			Action string `json:"action"`
			ID     string `json:"id"`
		}{op.Action, op.ID})
	default:
		value := op.Value
		if value == nil {
			value = entityedit.Item{}
		}
		return json.Marshal(struct {
			Action   string          `json:"action"`
			Entity   string          `json:"entity"`
			ID       string          `json:"id"`
			ParentID *string         `json:"parent_id"`
			Index    *int            `json:"index"`
			Value    entityedit.Item `json:"value"`
		}{op.Action, op.Entity, op.ID, op.ParentID, op.Index, value})
	}
}
func (op *Operation) UnmarshalJSON(raw []byte) error {
	type plain Operation
	var value plain
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	allowed := map[string]bool{"action": true, "id": true}
	switch value.Action {
	case "split":
		allowed["new_id"] = true
		allowed["at_ms"] = true
	case "merge_next":
	case "insert", "update", "remove", "move", "duplicate":
		for _, key := range []string{"entity", "parent_id", "index", "value"} {
			allowed[key] = true
		}
	default:
		return invalid("编辑操作无效")
	}
	for key := range fields {
		if !allowed[key] {
			return invalid("编辑操作包含未知字段")
		}
	}
	if value.Value == nil {
		value.Value = entityedit.Item{}
	}
	*op = Operation(value)
	return nil
}
