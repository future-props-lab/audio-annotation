package httpapi

import (
	"bytes"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDocumentWritesRefreshSessionInsideTransaction(t *testing.T) {
	const base = taskPath + "/project"
	const batch = `{"expected_revision":0,"request_id":"edit-once","operations":[{"action":"update","entity":"segment","id":"seg1","value":{"text":"changed"}}]}`
	for _, route := range []struct{ method, path, body, table string }{
		{"PUT", "/document", `{"expected_revision":0,"speakers":[],"segments":[]}`, "audio_annotation_documents"},
		{"POST", "/document/operations", batch, "audio_annotation_documents"},
		{"PUT", "/waveform", `{"expected_revision":0,"duration_ms":1000,"peaks":[[0,0.5]]}`, "audio_annotation_waveforms"},
	} {
		t.Run(strings.TrimPrefix(route.path, "/"), func(t *testing.T) {
			h := newTranscriptionRig(t)
			call := func() *httptest.ResponseRecorder {
				return h.request(t.Context(), route.method, base+route.path, "application/json", strings.NewReader(route.body))
			}
			revision := func() int {
				t.Helper()
				var v int
				if err := h.db.QueryRow("SELECT revision FROM " + route.table + " WHERE project_id='project'").Scan(&v); err != nil {
					t.Fatal(err)
				}
				return v
			}
			h.auth.changeSessionAt = h.auth.checks + 3
			denied := call()
			h.auth.changeSessionAt = 0
			if denied.Code != 401 || revision() != 0 {
				t.Fatalf("late revocation returned %d at revision %d", denied.Code, revision())
			}
			var receipts int
			if err := h.db.QueryRow("SELECT count(*) FROM project_operation_receipts WHERE resource_kind='annotation'").Scan(&receipts); err != nil || receipts != 0 {
				t.Fatal("receipt survived rollback", receipts, err)
			}
			first := call()
			if first.Code != 200 || revision() != 1 {
				t.Fatal(first.Code, first.Body.String())
			}
			h.auth.changeSessionAt = h.auth.checks + 3
			denied = call()
			h.auth.changeSessionAt = 0
			if denied.Code != 401 || strings.Contains(denied.Body.String(), "current_revision") || strings.Contains(denied.Body.String(), "changed") {
				t.Fatal("unauthorized replay or conflict", denied.Code)
			}
			replay := call()
			if route.method == "POST" {
				if replay.Code != 200 || replay.Body.String() != first.Body.String() {
					t.Fatal("authorized replay", replay.Code)
				}
			} else if replay.Code != 409 || !strings.Contains(replay.Body.String(), "current_revision") {
				t.Fatal("revision conflict", replay.Code)
			}
			if revision() != 1 {
				t.Fatal("reapplied edit")
			}
			if data, err := os.ReadFile(h.source); err != nil || !bytes.Equal(data, sampleWAV()) {
				t.Fatal("modified original")
			}
		})
	}
}

func TestDocumentSessionRevokedDuringStorageWait(t *testing.T) {
	h := newTranscriptionRig(t)
	waits := h.db.Stats().WaitCount
	tx, err := h.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	done := make(chan int, 1)
	go func() {
		done <- h.request(t.Context(), "PUT", taskPath+"/project/document", "application/json", strings.NewReader(`{"expected_revision":0,"speakers":[],"segments":[]}`)).Code
	}()
	deadline := time.Now().Add(3 * time.Second)
	for h.db.Stats().WaitCount == waits {
		if time.Now().After(deadline) {
			tx.Rollback()
			t.Fatal("request did not wait for storage", <-done)
		}
		time.Sleep(time.Millisecond)
	}
	h.auth.blocked.Store(true)
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if status := <-done; status != 401 {
		t.Fatal("blocked write", status)
	}
	var revision int
	if err := h.db.QueryRow("SELECT revision FROM audio_annotation_documents WHERE project_id='project'").Scan(&revision); err != nil || revision != 0 {
		t.Fatal("revoked mutation", revision, err)
	}
}
