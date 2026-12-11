package document

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

func sameJSON(t *testing.T, a, b []byte) {
	t.Helper()
	var left, right any
	if err := json.Unmarshal(a, &left); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &right); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(left, right) {
		t.Fatalf("Python/Go document mismatch\nGo: %s\nPython: %s", a, b)
	}
}
func TestPythonDocumentEditingAndExportCompatibility(t *testing.T) {
	data, err := os.ReadFile("testdata/python-documents.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name       string          `json:"name"`
			Duration   int64           `json:"duration_ms"`
			Input      json.RawMessage `json:"input"`
			Valid      bool            `json:"valid"`
			Normalized json.RawMessage `json:"normalized"`
		} `json:"cases"`
		Editing struct {
			Current    json.RawMessage `json:"current"`
			Operations []struct {
				Name        string          `json:"name"`
				Command     json.RawMessage `json:"command"`
				Fingerprint string          `json:"fingerprint"`
				Result      json.RawMessage `json:"result"`
			} `json:"operations"`
		} `json:"editing"`
		SRT string `json:"srt"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, test := range fixture.Cases {
		t.Run(test.Name, func(t *testing.T) {
			var body Put
			err := json.Unmarshal(test.Input, &body)
			if err == nil {
				err = body.Content.Normalize(test.Duration)
			}
			if (err == nil) != test.Valid {
				t.Fatal("validation differs from Python", err)
			}
			if test.Valid {
				raw, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				sameJSON(t, raw, test.Normalized)
			}
		})
	}
	var current Put
	if err := json.Unmarshal(fixture.Editing.Current, &current); err != nil {
		t.Fatal(err)
	}
	if err := current.Normalize(2000); err != nil {
		t.Fatal(err)
	}
	for _, test := range fixture.Editing.Operations {
		t.Run(test.Name, func(t *testing.T) {
			var command Batch
			if err := json.Unmarshal(test.Command, &command); err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(current)
			result, err := Transform(current.Content, command, 2000)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(Put{Content: result, Expected: command.Expected})
			if err != nil {
				t.Fatal(err)
			}
			sameJSON(t, raw, test.Result)
			after, _ := json.Marshal(current)
			if string(before) != string(after) {
				t.Fatal("editing mutated saved source")
			}
			canonical, err := jsonio.PythonJSON(command)
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(canonical)
			if hex.EncodeToString(sum[:]) != test.Fingerprint {
				t.Fatalf("legacy operation fingerprint changed: %s", canonical)
			}
		})
	}
	srt, err := SRT(current.Content, 2000)
	if err != nil || string(srt) != fixture.SRT {
		t.Fatal("SRT encoding or timestamps changed", err, string(srt))
	}
}
func TestWaveformAndInvalidEditProtectSource(t *testing.T) {
	for _, wave := range []Waveform{{Duration: 1000, Peaks: [][]float64{{0, 2}}}, {Duration: 1000, Peaks: [][]float64{{0, 1}, {0}}}, {Duration: 1000, Peaks: [][]float64{}}} {
		if err := wave.Validate(); err == nil {
			t.Fatal("invalid waveform accepted")
		}
	}
	if err := (Waveform{Duration: 1000, Peaks: [][]float64{{0, -1, 1}, {0, .2, .4}}}).Validate(); err != nil {
		t.Fatal(err)
	}
	c := Content{Segments: []Segment{{ID: "seg", Start: 0, End: 1000, Text: "keep"}}}
	if err := c.Normalize(1000); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	before, _ := json.Marshal(c)
	if _, err := Transform(c, Batch{Expected: &zero, RequestID: "bad", Operations: []Operation{{Action: "split", ID: "seg", NewID: "next", At: 50}}}, 1000); err == nil {
		t.Fatal("too short split accepted")
	}
	after, _ := json.Marshal(c)
	if string(before) != string(after) {
		t.Fatal("failed edit changed original")
	}
}
