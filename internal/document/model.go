// Package document owns annotation document validation and transformations in Go.
package document

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

var stableID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
var color = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
var languageCode = regexp.MustCompile(`^[A-Za-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)
var emotionColors = []string{"#28B8A7", "#4C8FE8", "#9B62D0", "#E7A72F", "#ED7A52", "#D85E9D", "#7586E5", "#46B978"}

type Speaker struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}
type Emotion struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}
type Emotions []Emotion

func (e *Emotions) UnmarshalJSON(raw []byte) error {
	var values []json.RawMessage
	if string(raw) == "null" {
		return fmt.Errorf("custom_emotions must be a list")
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	result := make(Emotions, 0, len(values))
	for index, value := range values {
		var item Emotion
		if len(value) > 0 && value[0] == '"' {
			if err := json.Unmarshal(value, &item.Name); err != nil {
				return err
			}
			item.Color = emotionColors[index%len(emotionColors)]
		} else if err := json.Unmarshal(value, &item); err != nil {
			return err
		}
		result = append(result, item)
	}
	*e = result
	return nil
}

type LocalizedText struct {
	Language string `json:"language"`
	Text     string `json:"text"`
}
type SpeakerEmotion struct {
	SpeakerID string `json:"speaker_id"`
	Emotion   string `json:"emotion"`
}
type Segment struct {
	ID              string           `json:"id"`
	Start           int64            `json:"start_ms"`
	End             int64            `json:"end_ms"`
	SpeakerID       *string          `json:"speaker_id"`
	SpeakerIDs      []string         `json:"speaker_ids"`
	Emotion         *string          `json:"emotion"`
	SpeakerEmotions []SpeakerEmotion `json:"speaker_emotions"`
	Text            string           `json:"text"`
	Language        *string          `json:"language"`
	LocalizedTexts  []LocalizedText  `json:"localized_texts"`
	Status          string           `json:"status"`
}

func (s *Segment) UnmarshalJSON(raw []byte) error {
	type plain Segment
	value := plain{SpeakerIDs: []string{}, SpeakerEmotions: []SpeakerEmotion{}, LocalizedTexts: []LocalizedText{}, Status: "draft"}
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	*s = Segment(value)
	return nil
}

type Content struct {
	Schema   string    `json:"schema_version"`
	Speakers []Speaker `json:"speakers"`
	Emotions Emotions  `json:"custom_emotions"`
	Segments []Segment `json:"segments"`
}
type Snapshot struct {
	Content
	ProjectID string `json:"project_id"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at"`
}
type Put struct {
	Content
	Expected *int64 `json:"expected_revision"`
}

func invalid(detail string) error { return fault.New(422, "validation", detail) }
func bounded(value string, min, max int) bool {
	n := utf8.RuneCountInString(value)
	return n >= min && n <= max
}
func validLanguage(value string) bool {
	return bounded(value, 2, 35) && languageCode.MatchString(value)
}
func (s *Segment) normalize() error {
	if !stableID.MatchString(s.ID) || s.Start < 0 || s.End <= 0 || len(s.SpeakerIDs) > 64 || len(s.SpeakerEmotions) > 64 || len(s.LocalizedTexts) > 32 || !bounded(s.Text, 0, 20000) {
		return invalid("片段标识、时间或内容无效")
	}
	if s.Status == "" {
		s.Status = "draft"
	}
	if s.Status != "draft" && s.Status != "reviewed" {
		return invalid("片段状态无效")
	}
	if s.SpeakerIDs == nil {
		s.SpeakerIDs = []string{}
	}
	if s.SpeakerEmotions == nil {
		s.SpeakerEmotions = []SpeakerEmotion{}
	}
	if s.LocalizedTexts == nil {
		s.LocalizedTexts = []LocalizedText{}
	}
	if s.SpeakerID != nil && !stableID.MatchString(*s.SpeakerID) {
		return invalid("主说话人标识无效")
	}
	if len(s.SpeakerIDs) == 0 && s.SpeakerID != nil {
		s.SpeakerIDs = []string{*s.SpeakerID}
	}
	ids := map[string]bool{}
	for _, id := range s.SpeakerIDs {
		if !stableID.MatchString(id) || ids[id] {
			return invalid("同一片段的说话人不能重复")
		}
		ids[id] = true
	}
	if s.SpeakerID != nil && len(s.SpeakerIDs) > 0 && *s.SpeakerID != s.SpeakerIDs[0] {
		return invalid("主说话人必须是说话人列表的第一项")
	}
	s.SpeakerID = nil
	if len(s.SpeakerIDs) > 0 {
		id := s.SpeakerIDs[0]
		s.SpeakerID = &id
	}
	if s.Emotion != nil {
		if !bounded(*s.Emotion, 0, 40) {
			return invalid("片段情绪过长")
		}
		v := textutil.Trim(*s.Emotion)
		s.Emotion = nil
		if v != "" {
			s.Emotion = &v
		}
	}
	if len(s.SpeakerEmotions) == 0 && s.Emotion != nil {
		for _, id := range s.SpeakerIDs {
			s.SpeakerEmotions = append(s.SpeakerEmotions, SpeakerEmotion{id, *s.Emotion})
		}
	}
	assigned := map[string]bool{}
	emotions := map[string]bool{}
	for index := range s.SpeakerEmotions {
		e := &s.SpeakerEmotions[index]
		if !stableID.MatchString(e.SpeakerID) || !ids[e.SpeakerID] || assigned[e.SpeakerID] || !bounded(e.Emotion, 1, 40) {
			return invalid("说话人情绪必须唯一且绑定到该片段已选说话人")
		}
		e.Emotion = textutil.Trim(e.Emotion)
		if e.Emotion == "" {
			return invalid("情绪不能为空")
		}
		assigned[e.SpeakerID] = true
		emotions[e.Emotion] = true
	}
	if len(s.SpeakerEmotions) > 0 {
		s.Emotion = nil
		if len(emotions) == 1 {
			for value := range emotions {
				s.Emotion = &value
			}
		}
	} else if len(s.SpeakerIDs) > 0 {
		s.Emotion = nil
	}
	if s.Language != nil {
		if !validLanguage(*s.Language) {
			return invalid("原文语言无效")
		}
		value := strings.ToLower(*s.Language)
		s.Language = &value
	}
	languages := map[string]bool{}
	for index := range s.LocalizedTexts {
		text := &s.LocalizedTexts[index]
		if !validLanguage(text.Language) || !bounded(text.Text, 0, 20000) {
			return invalid("附加语言版本无效")
		}
		text.Language = strings.ToLower(text.Language)
		if languages[text.Language] || (s.Language != nil && *s.Language == text.Language) {
			return invalid("同一片段不能重复添加同一种语言")
		}
		languages[text.Language] = true
	}
	return nil
}

func (c *Content) Normalize(duration int64) error {
	if c.Schema == "" {
		c.Schema = "1.0"
	}
	if c.Schema != "1.0" || len(c.Speakers) > 64 || len(c.Emotions) > 64 || len(c.Segments) > 5000 || duration <= 0 || duration > 3600000 {
		return invalid("标注文档版本、数量或音频时长无效")
	}
	if c.Speakers == nil {
		c.Speakers = []Speaker{}
	}
	if c.Emotions == nil {
		c.Emotions = Emotions{}
	}
	if c.Segments == nil {
		c.Segments = []Segment{}
	}
	ids, names := map[string]bool{}, map[string]bool{}
	for index := range c.Speakers {
		s := &c.Speakers[index]
		if !stableID.MatchString(s.ID) || ids[s.ID] || !bounded(s.Name, 1, 80) || !color.MatchString(s.Color) {
			return invalid("说话人标识、名称或颜色无效")
		}
		s.Name = textutil.Trim(s.Name)
		name := textutil.Fold(s.Name)
		if name == "" || names[name] {
			return invalid("说话人名称不能为空或重复")
		}
		ids[s.ID] = true
		names[name] = true
	}
	names = map[string]bool{}
	for index := range c.Emotions {
		e := &c.Emotions[index]
		if !bounded(e.Name, 1, 40) || !color.MatchString(e.Color) {
			return invalid("自定义情绪名称或颜色无效")
		}
		e.Name = textutil.Trim(e.Name)
		name := textutil.Fold(e.Name)
		if name == "" || names[name] {
			return invalid("自定义情绪不能为空或重复")
		}
		names[name] = true
	}
	segmentIDs := map[string]bool{}
	previous := int64(-1)
	for index := range c.Segments {
		s := &c.Segments[index]
		if err := s.normalize(); err != nil {
			return err
		}
		if segmentIDs[s.ID] {
			return invalid("片段 ID 不能重复")
		}
		segmentIDs[s.ID] = true
		if s.End-s.Start < 100 {
			return fault.New(422, "segment_too_short", "片段长度不能小于 100 毫秒")
		}
		if s.End > duration {
			return fault.New(422, "segment_out_of_range", "片段超出音频时长")
		}
		if s.Start < previous {
			return fault.New(422, "segments_unsorted", "片段必须按开始时间排序")
		}
		for _, id := range s.SpeakerIDs {
			if !ids[id] {
				return fault.New(422, "speaker_not_found", "片段引用了不存在的说话人")
			}
		}
		previous = s.Start
	}
	return nil
}

type Waveform struct {
	Duration int64       `json:"duration_ms"`
	Peaks    [][]float64 `json:"peaks"`
}

func (w Waveform) Validate() error {
	if w.Duration <= 0 || w.Duration > 3600000 || len(w.Peaks) < 1 || len(w.Peaks) > 2 {
		return invalid("音频时长或声道数量无效")
	}
	length := len(w.Peaks[0])
	if length < 1 || length > 36000 {
		return invalid("每个声道必须包含 1 到 36000 个峰值")
	}
	for _, channel := range w.Peaks {
		if len(channel) != length {
			return invalid("各声道峰值数量必须一致")
		}
		for _, v := range channel {
			if math.IsNaN(v) || math.IsInf(v, 0) || v < -1 || v > 1 {
				return invalid("峰值必须位于 -1 到 1 之间")
			}
		}
	}
	return nil
}
