package document

import (
	"cmp"
	"slices"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

type TranscriptSegment struct {
	Speaker string `json:"speaker"`
	Start   int64  `json:"start_ms"`
	End     int64  `json:"end_ms"`
	Text    string `json:"text"`
}

// Transcription converts detached source timestamps without changing the recording.
// ids belongs to the caller so retries can generate the same document identifiers.
func Transcription(text string, segments []TranscriptSegment, duration int64, ids func() string) (Content, error) {
	result := Content{Schema: "1.0", Speakers: []Speaker{}, Emotions: Emotions{}, Segments: []Segment{}}
	if ids == nil || len(segments) > 5000 {
		return result, invalid("识别片段数量或编号生成器无效")
	}
	if len(segments) == 0 {
		text = textutil.Trim(text)
		if text == "" {
			return result, fault.New(422, "transcription_empty", "识别结果没有可导入的文本或时间戳片段")
		}
		if !bounded(text, 0, 20000) {
			return result, fault.New(422, "transcription_text_too_long", "识别全文超过单个标注片段允许的长度")
		}
		result.Segments = append(result.Segments, Segment{ID: ids(), Start: 0, End: duration, Text: text, Status: "draft"})
	} else {
		ordered := make([]TranscriptSegment, 0, len(segments))
		for _, v := range segments {
			if !bounded(v.Speaker, 0, 80) || !bounded(v.Text, 0, 20000) || v.Start < 0 || v.End < 0 {
				return result, fault.New(422, "transcription_segments_invalid", "识别结果包含无效的时间戳或片段内容")
			}
			if v.End < v.Start || v.End-v.Start >= 100 {
				ordered = append(ordered, v)
			}
		}
		slices.SortStableFunc(ordered, func(a, b TranscriptSegment) int {
			if v := cmp.Compare(a.Start, b.Start); v != 0 {
				return v
			}
			return cmp.Compare(a.End, b.End)
		})
		speakers := map[string]string{}
		for _, v := range ordered {
			label := textutil.Trim(v.Speaker)
			folded := textutil.Fold(label)
			var speaker *string
			if label != "" && folded != "unknown" {
				id, ok := speakers[folded]
				if !ok {
					if len(result.Speakers) >= 64 {
						return result, fault.New(422, "too_many_speakers", "识别结果中的说话人超过 64 个")
					}
					id = ids()
					speakers[folded] = id
					result.Speakers = append(result.Speakers, Speaker{ID: id, Name: label, Color: emotionColors[len(result.Speakers)%len(emotionColors)]})
				}
				speaker = &id
			}
			if v.End <= v.Start {
				return result, fault.New(422, "transcription_segments_invalid", "识别结果包含无效的时间戳或片段内容")
			}
			result.Segments = append(result.Segments, Segment{ID: ids(), Start: v.Start, End: v.End, SpeakerID: speaker, Text: v.Text, Status: "draft"})
		}
	}
	if err := result.Normalize(duration); err != nil {
		return result, err
	}
	return result, nil
}
