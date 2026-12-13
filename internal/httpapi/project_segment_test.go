package httpapi

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
)

const segmentAudio = transcriptionBase + "segments/seg1/audio?expected_revision=0"

func checkSegmentFiles(t *testing.T, h *transcriptionRig) {
	t.Helper()
	if src, err := os.ReadFile(h.source); err != nil || !bytes.Equal(src, sampleWAV()) {
		t.Fatal("original changed", err)
	}
	if files, err := filepath.Glob(filepath.Join(h.root, "annotation-clip-*")); err != nil || len(files) > 0 {
		t.Fatal("clip staging not empty", files, err)
	}
}

func TestSegmentAudioRevokedDuringCrop(t *testing.T) {
	ffmpeg := mediatools.Discover().FFmpeg
	if ffmpeg == "" {
		t.Skip("configure FPL_MEDIA_ENGINE_TOOL_DIRECTORY for segment cropping")
	}
	// Block at the real tool boundary, after authentication and before the crop.
	gate := t.TempDir()
	if err := os.Symlink(ffmpeg, filepath.Join(gate, "real")); err != nil {
		t.Fatal(err)
	}
	const wrapper = `#!/bin/sh
set -eu
dir=${0%/*}
: > "$dir/started"
while [ ! -f "$dir/release" ]; do sleep 0.01; done
exec "$dir/real" "$@"
`
	if err := os.WriteFile(filepath.Join(gate, "ffmpeg"), []byte(wrapper), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FPL_MEDIA_ENGINE_TOOL_DIRECTORY", gate)
	h := newTranscriptionRig(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- h.request(t.Context(), "GET", segmentAudio, "", nil) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(gate, "started")); err == nil {
			break
		}
		select {
		case w := <-done:
			t.Fatal("crop never started", w.Code)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("crop did not start")
		}
		time.Sleep(time.Millisecond)
	}
	h.auth.blocked.Store(true)
	if err := os.WriteFile(filepath.Join(gate, "release"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	w := <-done
	checkSegmentFiles(t, h)
	if w.Code != 401 || w.Header().Get("Content-Disposition") != "" ||
		strings.HasPrefix(w.Header().Get("Content-Type"), "audio/") || bytes.Contains(w.Body.Bytes(), []byte("RIFF")) {
		t.Fatalf("revoked download: %d %s bytes=%d WAV=%t", w.Code, w.Header().Get("Content-Type"), w.Body.Len(), bytes.HasPrefix(w.Body.Bytes(), []byte("RIFF")))
	}
}

func TestSegmentAudioRangeAndSavedTranscription(t *testing.T) {
	if mediatools.Discover().FFmpeg == "" {
		t.Skip("configure FPL_MEDIA_ENGINE_TOOL_DIRECTORY for segment cropping")
	}
	h := newTranscriptionRig(t)
	full := h.request(t.Context(), "GET", segmentAudio, "", nil)
	if full.Code != 200 || full.Header().Get("Content-Type") != "audio/wav" ||
		full.Header().Get("Content-Disposition") != `attachment; filename="segment.wav"` ||
		!bytes.HasPrefix(full.Body.Bytes(), []byte("RIFF")) || full.Body.Len() < 16000 || full.Body.Len() > 16384 {
		t.Fatal("unexpected half-second clip", full.Code, full.Body.Len())
	}
	r := httptest.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1:9365"+segmentAudio, nil)
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	r.Header.Set("Range", "bytes=4-19")
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	if w.Code != 206 || w.Header().Get("Content-Range") != fmt.Sprintf("bytes 4-19/%d", full.Body.Len()) ||
		!bytes.Equal(w.Body.Bytes(), full.Body.Bytes()[4:20]) {
		t.Fatal("unexpected range", w.Code, w.Header().Get("Content-Range"))
	}
	saved := h.saved(t, "crop-comparison", `{"expected_revision":0,"model_id":"model","language":"zh"}`)
	if saved.Code != 200 || !bytes.Equal(h.core.content, full.Body.Bytes()) {
		t.Fatal("transcription and download must use the same crop", saved.Code, len(h.core.content))
	}
	checkSegmentFiles(t, h)
}

func TestSegmentLookup(t *testing.T) {
	for _, route := range []string{"audio", "transcribe-saved"} {
		t.Run(route, func(t *testing.T) {
			h := newTranscriptionRig(t)
			request := func(id string, rev int) *httptest.ResponseRecorder {
				path := transcriptionBase + "segments/" + id + "/" + route
				if route == "audio" {
					return h.request(t.Context(), "GET", fmt.Sprintf("%s?expected_revision=%d", path, rev), "", nil)
				}
				return h.post(t.Context(), path, "invalid-selection", "application/json", strings.NewReader(fmt.Sprintf(`{"expected_revision":%d,"model_id":"model"}`, rev)))
			}
			if w := request("missing", 0); w.Code != 404 || !strings.Contains(w.Body.String(), "not_found") {
				t.Fatal(w.Code, w.Body.String())
			}
			if w := request("missing", 1); w.Code != 409 || !strings.Contains(w.Body.String(), "original") {
				t.Fatal(w.Code, w.Body.String())
			}
			h.auth.changeSessionAt = h.auth.checks + 2
			if w := request("seg1", 1); w.Code != 401 || strings.Contains(w.Body.String(), `"current"`) || strings.Contains(w.Body.String(), "original") {
				t.Errorf("changed session got %d snapshot=%t", w.Code, strings.Contains(w.Body.String(), "original"))
			}
			if h.core.models != 0 || h.core.uploads != 0 || h.core.submits != 0 {
				t.Fatal("invalid selection reached transcription")
			}
		})
	}
}
