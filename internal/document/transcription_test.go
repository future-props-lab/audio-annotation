package document

import (
	"fmt"
	"testing"
)

func TestTranscriptKeepsTimestampsAndFoldsSpeakerNames(t *testing.T) {
	n := 0
	ids := func() string { n++; return fmt.Sprintf("id-%d", n) }
	input := []TranscriptSegment{{Speaker: "STRASSE", Start: 300, End: 500, Text: "second"}, {Speaker: " Straße ", Start: 0, End: 200, Text: "first"}, {Speaker: "unknown", Start: 200, End: 250, Text: "discard too short"}}
	result, err := Transcription("", input, 1000, ids)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Speakers) != 1 || result.Speakers[0].Name != "Straße" || len(result.Segments) != 2 || result.Segments[0].Start != 0 || result.Segments[1].Start != 300 || *result.Segments[0].SpeakerID != *result.Segments[1].SpeakerID {
		t.Fatal(result)
	}
	if input[0].Start != 300 {
		t.Fatal("source changed")
	}
	if _, err := Transcription("", []TranscriptSegment{{Start: 500, End: 400}}, 1000, ids); err == nil {
		t.Fatal("reversed timestamp accepted")
	}
	if _, err := Transcription("", []TranscriptSegment{{Start: 900, End: 1100}}, 1000, ids); err == nil {
		t.Fatal("out of range accepted")
	}
	if _, err := Transcription("  ", nil, 1000, ids); err == nil {
		t.Fatal("empty result accepted")
	}
	result, err = Transcription(" whole ", nil, 1000, ids)
	if err != nil || result.Segments[0].Text != "whole" || result.Segments[0].End != 1000 {
		t.Fatal(result, err)
	}
}
