package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func fixture(t *testing.T) (*Store, *sql.DB) {
	t.Helper()
	ctx := context.Background()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "annotation")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, statement := range []string{
		`INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms) VALUES('project','owner','synthetic-audio','Synthetic',2000)`,
		`INSERT INTO audio_annotation_documents(project_id,segments) VALUES('project','[{"id":"seg1","start_ms":0,"end_ms":2000,"text":"original"}]')`,
		`INSERT INTO audio_annotation_waveforms(project_id,duration_ms) VALUES('project',2000)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	return New(db), db
}
func command(t *testing.T) document.Batch {
	t.Helper()
	var body document.Batch
	if err := json.Unmarshal([]byte(`{"expected_revision":0,"request_id":"once","operations":[{"action":"update","entity":"segment","id":"seg1","value":{"text":"changed"}}]}`), &body); err != nil {
		t.Fatal(err)
	}
	return body
}
func TestConcurrentIdempotentEditingAndOwnerIsolation(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	body := command(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			v, err := s.EditDocument(ctx, "owner", "project", body)
			if err != nil || v.Revision != 1 || v.Segments[0].Text != "changed" {
				t.Error("concurrent replay", err)
			}
		})
	}
	wg.Wait()
	var count int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM project_operation_receipts").Scan(&count); err != nil || count != 1 {
		t.Fatal("operation receipt duplicated", count, err)
	}
	if _, err := s.Document(ctx, "other-owner", "project"); err == nil {
		t.Fatal("cross-owner read")
	}
	if _, err := s.EditDocument(ctx, "other-owner", "project", body); err == nil {
		t.Fatal("cross-owner receipt replay")
	}
	body.Operations[0].Value["text"] = json.RawMessage(`"different"`)
	var problem *fault.Error
	if _, err := s.EditDocument(ctx, "owner", "project", body); !errors.As(err, &problem) || problem.Code != "idempotency_conflict" {
		t.Fatal("request ID reused for different input", err)
	}
	body.RequestID = "stale"
	if _, err := s.EditDocument(ctx, "owner", "project", body); !errors.As(err, &problem) || problem.Code != "revision_conflict" || !json.Valid(problem.Current) {
		t.Fatal("stale edit lost current snapshot", err)
	}
	v, err := s.Document(ctx, "owner", "project")
	if err != nil || v.Revision != 1 || v.Segments[0].Text != "changed" {
		t.Fatal("conflict overwrote saved document", err)
	}
}
func TestReceiptFailureRollsBackDocument(t *testing.T) {
	s, db := fixture(t)
	ctx := context.Background()
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_receipt BEFORE INSERT ON project_operation_receipts BEGIN SELECT RAISE(ABORT,'synthetic receipt failure'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EditDocument(ctx, "owner", "project", command(t)); err == nil {
		t.Fatal("failed receipt accepted")
	}
	v, err := s.Document(ctx, "owner", "project")
	if err != nil || v.Revision != 0 || v.Segments[0].Text != "original" {
		t.Fatal("document committed without receipt", err)
	}
}
func TestPutAndWaveformCAS(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	v, err := s.Document(ctx, "owner", "project")
	if err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	v.Segments[0].Text = "whole document"
	if _, err := s.PutDocument(ctx, "other-owner", "project", document.Put{Content: v.Content, Expected: &zero}); err == nil {
		t.Fatal("cross-owner write")
	}
	if updated, err := s.PutDocument(ctx, "owner", "project", document.Put{Content: v.Content, Expected: &zero}); err != nil || updated.Revision != 1 {
		t.Fatal("document CAS", err)
	}
	if _, err := s.PutDocument(ctx, "owner", "project", document.Put{Content: v.Content, Expected: &zero}); err == nil {
		t.Fatal("stale full document overwrote saved data")
	}
	wave := document.Waveform{Duration: 2050, Peaks: [][]float64{{0, .5, -.5}}}
	if result, err := s.PutWaveform(ctx, "owner", "project", 0, wave); err != nil || result.Duration != 2000 || result.Revision != 1 {
		t.Fatal("waveform CAS or canonical duration", err)
	}
	if _, err := s.PutWaveform(ctx, "owner", "project", 0, wave); err == nil {
		t.Fatal("stale waveform accepted")
	}
	wave.Duration = 3000
	if _, err := s.PutWaveform(ctx, "owner", "project", 1, wave); err == nil {
		t.Fatal("mismatching audio duration accepted")
	}
}

func TestProjectProjectionRenameAndOwnerFilter(t *testing.T) {
	s, _ := fixture(t)
	ctx := context.Background()
	lookup := func(ctx context.Context, owner, id string) (SourceAudio, error) {
		if owner != "owner" || id != "synthetic-audio" {
			t.Fatal("unscoped asset read")
		}
		return SourceAudio{ID: id, DisplayName: "Synthetic audio", OriginalFilename: "test.wav", MIMEType: "audio/wav", ByteSize: 10}, nil
	}
	rows, err := s.Projects(ctx, "other-owner", "", lookup)
	if err != nil || len(rows) != 0 {
		t.Fatal("project list leaked ownership", err)
	}
	rows, err = s.Projects(ctx, "owner", "synthetic", lookup)
	if err != nil || len(rows) != 1 || rows[0].SegmentCount != 1 || rows[0].Preview.Text != "original" {
		t.Fatal("project projection", err)
	}
	p, err := s.Rename(ctx, "owner", "project", " renamed ", 0, lookup)
	if err != nil || p.Title != "renamed" || p.Revision != 1 {
		t.Fatal("rename CAS", err)
	}
	if _, err := s.Rename(ctx, "owner", "project", "stale", 0, lookup); err == nil {
		t.Fatal("stale rename accepted")
	}
	rows, err = s.Projects(ctx, "owner", "renamed", lookup)
	if err != nil || len(rows) != 1 || rows[0].Title != "renamed" {
		t.Fatal("stale rename overwrote data", err)
	}
}

func TestPythonPreviewVersionAndProjection(t *testing.T) {
	raw, err := os.ReadFile("testdata/python-preview.json")
	if err != nil {
		t.Fatal(err)
	}
	w := Waveform{Waveform: document.Waveform{Duration: 2000, Peaks: [][]float64{{0, .5, -.5}, {.1, -.8, .3}}}, Revision: 2}
	d := document.Snapshot{Content: document.Content{Segments: []document.Segment{{Text: "合成预览 😀"}}}, Revision: 3}
	result, err := preview(w, d, 2000)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var expected, actual any
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(encoded, &actual); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(expected, actual) {
		t.Fatalf("preview changed from Python\nGo: %s\nPython: %s", encoded, raw)
	}
}
