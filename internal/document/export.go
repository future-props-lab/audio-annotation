package document

import (
	"fmt"
	"strings"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

func joinText(a, b string) string {
	values := []string{}
	for _, v := range []string{a, b} {
		if v = textutil.Trim(v); v != "" {
			values = append(values, v)
		}
	}
	return strings.Join(values, "\n")
}
func timestamp(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}
func SRT(current Content, duration int64) ([]byte, error) {
	c, err := clone(current)
	if err != nil {
		return nil, err
	}
	if err := c.Normalize(duration); err != nil {
		return nil, err
	}
	stableSort(c.Segments)
	names := map[string]string{}
	for _, s := range c.Speakers {
		names[s.ID] = s.Name
	}
	blocks := []string{}
	for i, s := range c.Segments {
		if len(s.SpeakerIDs) == 0 || textutil.Trim(s.Text) == "" {
			return nil, fault.New(422, "incomplete_annotation", "存在缺少说话人或内容的片段")
		}
		speakers := []string{}
		for _, id := range s.SpeakerIDs {
			speakers = append(speakers, names[id])
		}
		blocks = append(blocks, fmt.Sprintf("%d\n%s --> %s\n%s：%s\n", i+1, timestamp(s.Start), timestamp(s.End), strings.Join(speakers, "、"), textutil.Trim(s.Text)))
	}
	return []byte("\ufeff" + strings.Join(blocks, "\n")), nil
}
