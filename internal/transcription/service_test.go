package transcription

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

func TestReceiptScopeAndInputFingerprint(t *testing.T) {
	input := Input{Project: "p", Segment: "s", End: 100, ModelID: "m"}
	key := func(owner, audio string) identity {
		t.Helper()
		k, err := identify(owner, "attempt", input, []byte(audio))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	base := key("owner", "A")
	if key("another", "A").ID == base.ID {
		t.Fatal("receipt crossed owner boundary")
	}
	changed := key("owner", "B")
	if changed.ID != base.ID || changed.Fingerprint == base.Fingerprint {
		t.Fatal("different audio must conflict with the same operation")
	}
	revision := int64(0)
	input.Revision = &revision
	saved := key("owner", "A")
	if saved.ID != base.ID || saved.Fingerprint == base.Fingerprint {
		t.Fatal("saved revision zero collided with upload")
	}
}

func TestRejectInvalidRecognitionInput(t *testing.T) {
	valid := Input{Segment: "s", Start: 100, End: 200, ModelID: "m"}
	for _, end := range []int64{math.MinInt64, 99, 199, 3600001} {
		input := valid
		input.End = end
		if _, err := identify("o", "attempt", input, []byte("a")); err == nil {
			t.Errorf("accepted end %d", end)
		}
	}
	if _, err := identify("o", "attempt", valid, nil); err == nil {
		t.Error("accepted empty audio")
	}
	if _, err := identify("o", "bad operation", valid, []byte("a")); err == nil {
		t.Error("accepted invalid operation")
	}
}

func TestRecognitionTextAndLanguage(t *testing.T) {
	text := strings.Repeat("文", 20000)
	task := protocol.Task{Text: " " + text + " ", Result: json.RawMessage("invalid")}
	result, err := recognitionResult(Input{}, nil, task)
	if err != nil || result.Text != text || result.ResolvedLanguage != "auto" || result.ResolvedTarget != nil {
		t.Fatal("direct text or language fallback changed", err)
	}
	task.Text = text + "文"
	task.Result = nil
	if _, err := recognitionResult(Input{}, nil, task); err == nil {
		t.Fatal("accepted oversized text")
	}
	task.Text = ""
	task.Result = json.RawMessage("invalid")
	if _, err := recognitionResult(Input{}, nil, task); err == nil {
		t.Fatal("accepted malformed response")
	}
}
