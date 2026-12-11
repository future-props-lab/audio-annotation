package document

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/entityedit"
)

type Operation struct {
	Action   string          `json:"action"`
	Entity   string          `json:"entity,omitempty"`
	ID       string          `json:"id"`
	ParentID *string         `json:"parent_id,omitempty"`
	Index    *int            `json:"index,omitempty"`
	Value    entityedit.Item `json:"value,omitempty"`
	NewID    string          `json:"new_id,omitempty"`
	At       int64           `json:"at_ms,omitempty"`
}
type Batch struct {
	Expected   *int64      `json:"expected_revision"`
	RequestID  string      `json:"request_id"`
	Operations []Operation `json:"operations"`
}

func clone(c Content) (Content, error) {
	if c.Speakers == nil {
		c.Speakers = []Speaker{}
	}
	if c.Emotions == nil {
		c.Emotions = Emotions{}
	}
	if c.Segments == nil {
		c.Segments = []Segment{}
	}
	data, err := json.Marshal(c)
	if err != nil {
		return Content{}, err
	}
	var out Content
	err = json.Unmarshal(data, &out)
	return out, err
}

func (c Content) Detached() (Content, error) { return clone(c) }
func stableSort(segments []Segment) {
	slices.SortStableFunc(segments, func(a, b Segment) int {
		if n := cmp.Compare(a.Start, b.Start); n != 0 {
			return n
		}
		if n := cmp.Compare(a.End, b.End); n != 0 {
			return n
		}
		return cmp.Compare(a.ID, b.ID)
	})
}
func Transform(current Content, body Batch, duration int64) (Content, error) {
	if body.Expected == nil || *body.Expected < 0 || !bounded(body.RequestID, 1, 64) || len(body.Operations) < 1 || len(body.Operations) > 1000 {
		return Content{}, invalid("需要有效的版本、请求编号和编辑操作")
	}
	data, err := clone(current)
	if err != nil {
		return Content{}, err
	}
	for _, op := range body.Operations {
		if !bounded(op.ID, 1, 64) {
			return Content{}, invalid("操作标识无效")
		}
		if op.Action == "split" || op.Action == "merge_next" {
			if op.Action == "merge_next" {
				stableSort(data.Segments)
			}
			index := -1
			for i, s := range data.Segments {
				if s.ID == op.ID {
					index = i
					break
				}
			}
			if index < 0 {
				return Content{}, invalid("操作目标不存在")
			}
			item := data.Segments[index]
			if op.Action == "split" {
				if !bounded(op.NewID, 1, 64) || op.At < 100 || op.At-item.Start < 100 || item.End-op.At < 100 {
					return Content{}, invalid("拆分后的片段不能短于 100 毫秒")
				}
				for _, s := range data.Segments {
					if s.ID == op.NewID {
						return Content{}, invalid("新片段 ID 已存在")
					}
				}
				clone := item
				clone.ID = op.NewID
				clone.Start = op.At
				clone.Text = ""
				clone.LocalizedTexts = []LocalizedText{}
				clone.Status = "draft"
				data.Segments[index].End = op.At
				data.Segments[index].Status = "draft"
				data.Segments = append(data.Segments, clone)
			} else {
				if index+1 >= len(data.Segments) {
					return Content{}, invalid("没有可合并的下一片段")
				}
				other := data.Segments[index+1]
				data.Segments = slices.Delete(data.Segments, index+1, index+2)
				item.End = max(item.End, other.End)
				item.Text = joinText(item.Text, other.Text)
				item.LocalizedTexts = []LocalizedText{}
				item.Status = "draft"
				data.Segments[index] = item
			}
		} else {
			if op.Entity != "speaker" && op.Entity != "segment" {
				return Content{}, invalid("编辑实体无效")
			}
			var encoded []byte
			if op.Entity == "speaker" {
				encoded, err = json.Marshal(data.Speakers)
			} else {
				encoded, err = json.Marshal(data.Segments)
			}
			if err != nil {
				return Content{}, err
			}
			var items []entityedit.Item
			if err := json.Unmarshal(encoded, &items); err != nil {
				return Content{}, err
			}
			items, err = entityedit.Edit(items, entityedit.Operation{Action: op.Action, ID: op.ID, ParentID: op.ParentID, Index: op.Index, Value: op.Value})
			if err != nil {
				return Content{}, err
			}
			encoded, err = json.Marshal(items)
			if err != nil {
				return Content{}, err
			}
			if op.Entity == "speaker" {
				err = json.Unmarshal(encoded, &data.Speakers)
			} else {
				err = json.Unmarshal(encoded, &data.Segments)
			}
			if err != nil {
				return Content{}, err
			}
			if op.Entity == "speaker" && op.Action == "remove" {
				for i := range data.Segments {
					s := &data.Segments[i]
					s.SpeakerIDs = slices.DeleteFunc(s.SpeakerIDs, func(id string) bool { return id == op.ID })
					s.SpeakerID = nil
					if len(s.SpeakerIDs) > 0 {
						id := s.SpeakerIDs[0]
						s.SpeakerID = &id
					}
				}
			}
			if op.Entity == "segment" && op.Action == "update" {
				if _, ok := op.Value["speaker_ids"]; ok {
					for i := range data.Segments {
						s := &data.Segments[i]
						if s.ID == op.ID {
							s.SpeakerID = nil
							if len(s.SpeakerIDs) > 0 {
								id := s.SpeakerIDs[0]
								s.SpeakerID = &id
							}
						}
					}
				}
			}
		}
		stableSort(data.Segments)
	}
	if err := data.Normalize(duration); err != nil {
		return Content{}, err
	}
	return data, nil
}
