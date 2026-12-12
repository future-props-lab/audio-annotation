package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
)

const taskPath = "/v1/audio-annotation/projects"
const taskInput = `{"title":"Created","asset_id":"audio"}`

func TestProjectWriteCredentialsAndReceipts(t *testing.T) {
	if mediatools.Discover().FFprobe == "" {
		t.Skip("configure FPL_MEDIA_ENGINE_TOOL_DIRECTORY for audio metadata")
	}
	h := newTranscriptionRig(t)
	call := func(method, path, body string, ids ...string) *httptest.ResponseRecorder {
		return h.request(t.Context(), method, path, "application/json", strings.NewReader(body), ids...)
	}
	create := func(op string) *httptest.ResponseRecorder { return call("POST", taskPath, taskInput, op) }
	count := func() int {
		t.Helper()
		var n int
		if err := h.db.QueryRow("SELECT count(*) FROM audio_annotation_projects WHERE id!='project'").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	t.Run("wait-for-storage", func(t *testing.T) {
		waits := h.db.Stats().WaitCount
		tx, err := h.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		done := make(chan int, 1)
		go func() { done <- create("blocked").Code }()
		deadline := time.Now().Add(5 * time.Second)
		for h.db.Stats().WaitCount == waits {
			if time.Now().After(deadline) {
				tx.Rollback()
				t.Fatal("request did not block", <-done)
			}
			time.Sleep(time.Millisecond)
		}
		h.auth.blocked.Store(true)
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		status := <-done
		h.auth.blocked.Store(false)
		if status != 401 || count() != 0 {
			t.Fatal(status, count())
		}
	})
	for _, step := range []struct {
		key   string
		check int
	}{{"after-probe", 2}, {"before-insert", 4}, {"before-commit", 5}} {
		n := count()
		h.auth.changeSessionAt = h.auth.checks + step.check
		w := create(step.key)
		h.auth.changeSessionAt = 0
		if w.Code != 401 || count() != n {
			t.Errorf("%s returned %d inserted %d", step.key, w.Code, count()-n)
		}
	}
	n := count()
	first := create("once")
	var project struct{ ID string }
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &project) != nil || project.ID == "" {
		t.Fatal(first.Code, first.Body.String())
	}
	if first.Header().Get("X-FPL-Operation-ID") != "once" {
		t.Error("missing operation ID")
	}
	h.auth.changeSessionAt = h.auth.checks + 3
	if w := create("once"); w.Code != 401 {
		t.Error("revoked replay", w.Code)
	}
	h.auth.changeSessionAt = 0
	if w := create("once"); w.Code != 200 || w.Body.String() != first.Body.String() || count() != n+1 {
		t.Fatal("replay", w.Code)
	}
	path := taskPath + "/" + project.ID
	h.auth.changeSessionAt = h.auth.checks + 3
	if w := call("PATCH", taskPath+"/project", `{"title":"renamed","expected_revision":0}`); w.Code != 401 {
		t.Error("rename after revocation", w.Code)
	}
	h.auth.changeSessionAt = h.auth.checks + 5
	remove := func() *httptest.ResponseRecorder { return call("DELETE", path+"?expected_revision=0", "", "remove") }
	if w := remove(); w.Code != 401 || count() != n+1 {
		t.Error("delete after revocation", w.Code, count())
	}
	h.auth.changeSessionAt = 0
	for range 2 {
		if w := remove(); w.Code != 200 || count() != n || w.Header().Get("X-FPL-Operation-ID") != "remove" {
			t.Fatal("delete", w.Code, count())
		}
	}
	h.auth.changeSessionAt = h.auth.checks + 3
	if w := remove(); w.Code != 401 {
		t.Error("revoked deletion replay", w.Code)
	}
	h.auth.changeSessionAt = 0
	if w := create("once"); w.Code != 410 || w.Header().Get("X-FPL-Operation-ID") != "once" {
		t.Error("deleted replay", w.Code)
	}
	if w := call("POST", taskPath, strings.Replace(taskInput, "Created", "New", 1), "once"); w.Code != 409 {
		t.Error("conflicting request", w.Code)
	}
	if data, err := os.ReadFile(h.source); err != nil || !bytes.Equal(data, sampleWAV()) {
		t.Fatal("source modified")
	}
}
func TestProjectOperationHeaders(t *testing.T) {
	h := newTranscriptionRig(t)
	for _, route := range []struct{ method, path, body string }{
		{"POST", taskPath, taskInput}, {"POST", "/v1/audio-annotation/imports", taskInput},
		{"POST", "/v1/audio-annotation/transcription-imports", `{"source_kind":"json","title":"Transcript","asset_id":"audio","text":"Test"}`},
		{"DELETE", taskPath + "/unknown?expected_revision=0", ""},
	} {
		call := func(ids ...string) *httptest.ResponseRecorder {
			return h.request(t.Context(), route.method, route.path, "application/json", strings.NewReader(route.body), ids...)
		}
		for _, ids := range [][]string{{""}, {" "}, {"one", "two"}, {"a,b"}, {"a/b"}, {strings.Repeat("x", 65)}} {
			if w := call(ids...); w.Code != 422 || w.Header().Get("X-FPL-Operation-ID") != "" {
				t.Errorf("%s invalid header %v: %d", route.path, ids, w.Code)
			}
		}
		if route.method == "POST" && mediatools.Discover().FFprobe != "" {
			w := call()
			id := w.Header().Get("X-FPL-Operation-ID")
			if w.Code != 200 || id == "" {
				t.Fatalf("missing ID %s: %d", route.path, w.Code)
			}
			if replay := call(id); replay.Code != 200 || replay.Body.String() != w.Body.String() {
				t.Errorf("%s generated ID did not replay", route.path)
			}
		}
	}
}
