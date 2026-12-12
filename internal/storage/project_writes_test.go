package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

func mutationFixture(t *testing.T) (*Store, *sql.DB, *sql.DB, *assets.Store, LookupAudio) {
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
	files, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { files.Close() })
	_, err = files.ExecContext(ctx, `INSERT INTO visual_assets(id,owner_user_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('audio','owner','test.wav','Synthetic','blob',2,'audio','audio/wav',3,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')`)
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Join(root, "assets")
	original := filepath.Join(root, "accounts", "owner", "library", "assets", "blob")
	os.MkdirAll(filepath.Dir(original), 0700)
	os.WriteFile(original, []byte("abc"), 0600)
	refs, err := assets.New(ctx, files, root)
	if err != nil {
		t.Fatal(err)
	}
	controller, err := retention.New(db, refs, "annotation_reference_mutations", "annotation")
	if err != nil {
		t.Fatal(err)
	}
	s := New(db)
	s.References = controller
	lookup := func(ctx context.Context, owner, id string) (SourceAudio, error) {
		a, err := refs.Describe(ctx, owner, id)
		return SourceAudio{ID: a.ID, DisplayName: a.DisplayName, OriginalFilename: a.OriginalFilename, MIMEType: a.MIMEType, ByteSize: a.ByteSize}, err
	}
	return s, db, files, refs, lookup
}
func number(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
func TestCreateProjectConcurrentReplayAndOriginalPreservation(t *testing.T) {
	s, db, files, refs, lookup := mutationFixture(t)
	ctx := context.Background()
	audio, err := lookup(ctx, "owner", "audio")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ids := make(chan string, 16)
	for range 16 {
		wg.Go(func() {
			p, err := s.CreateProject(ctx, "owner", "once", "Synthetic", audio, 1000, document.Content{}, allowProjectMutation)
			if err != nil {
				t.Error(err)
				return
			}
			ids <- p.ID
		})
	}
	wg.Wait()
	close(ids)
	id := ""
	for next := range ids {
		if id != "" && id != next {
			t.Fatal("duplicate creation from same request")
		}
		id = next
	}
	if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 1 || number(t, db, "SELECT count(*) FROM annotation_reference_mutations WHERE state='delivered'") != 1 || number(t, files, "SELECT count(*) FROM asset_reference_pins") != 1 {
		t.Fatal("creation was not atomically retained")
	}
	if _, err := s.CreateProject(ctx, "owner", "once", "Different", audio, 1000, document.Content{}, allowProjectMutation); err == nil {
		t.Fatal("same operation reused for changed title")
	}
	if err := s.DeleteProject(ctx, "other-owner", id, 0, "delete", lookup, allowProjectMutation); err == nil {
		t.Fatal("cross-owner project deletion")
	}
	if err := s.DeleteProject(ctx, "owner", id, 1, "stale-delete", lookup, allowProjectMutation); err == nil {
		t.Fatal("stale project deletion")
	}
	if err := s.DeleteProject(ctx, "owner", id, 0, "delete", lookup, allowProjectMutation); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "owner", id, 0, "delete", lookup, allowProjectMutation); err != nil {
		t.Fatal("lost deletion response did not replay", err)
	}
	if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 0 || number(t, db, "SELECT count(*) FROM audio_annotation_documents") != 0 || number(t, files, "SELECT count(*) FROM asset_reference_pins") != 0 {
		t.Fatal("deletion left current project/references")
	}
	f, _, err := refs.Content(ctx, "owner", "audio")
	if err != nil {
		t.Fatal("deleting annotation removed the original recording", err)
	}
	f.Close()
}
func TestFailedCreationRollsBackBusinessAndReleasesOnlyProvenPreparation(t *testing.T) {
	s, db, files, _, lookup := mutationFixture(t)
	ctx := context.Background()
	audio, err := lookup(ctx, "owner", "audio")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_project BEFORE INSERT ON audio_annotation_projects BEGIN SELECT RAISE(ABORT,'synthetic creation rejection'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateProject(ctx, "owner", "failed", "Synthetic", audio, 1000, document.Content{}, allowProjectMutation); err == nil {
		t.Fatal("rejected project creation accepted")
	}
	if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 0 || number(t, files, "SELECT count(*) FROM asset_prepared_pins") != 0 || number(t, files, "SELECT count(*) FROM visual_assets") != 1 {
		t.Fatal("rollback lost business/asset protection")
	}
}

func TestCreateRequiresAllRowsAndCanRetryAnAbortedAttempt(t *testing.T) {
	for _, table := range []string{"audio_annotation_projects", "audio_annotation_documents", "audio_annotation_waveforms"} {
		t.Run(table, func(t *testing.T) {
			s, db, files, _, lookup := mutationFixture(t)
			ctx := t.Context()
			audio, err := lookup(ctx, "owner", "audio")
			if err != nil {
				t.Fatal(err)
			}
			create := func() (Project, error) {
				return s.CreateProject(ctx, "owner", "once", "Synthetic", audio, 1000, document.Content{}, allowProjectMutation)
			}
			if _, err := db.Exec("CREATE TRIGGER ignore_create BEFORE INSERT ON " + table + " BEGIN SELECT RAISE(IGNORE); END"); err != nil {
				t.Fatal(err)
			}
			p, err := create()
			var problem *fault.Error
			if !errors.As(err, &problem) || problem.Status != 503 || p.ID != "" {
				t.Errorf("ignored insert: %s %v", p.ID, err)
			}
			if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 0 || number(t, files, "SELECT count(*) FROM asset_prepared_pins") != 0 || number(t, files, "SELECT count(*) FROM asset_reference_pins") != 0 {
				t.Error("partial project/reference rows")
			}
			if _, err := db.Exec("DROP TRIGGER ignore_create"); err != nil {
				t.Fatal(err)
			}
			if p, err = create(); err != nil || p.ID == "" || number(t, files, "SELECT count(*) FROM asset_reference_pins") != 1 {
				t.Fatal("retry", err)
			}
		})
	}
}

func TestDeletedAndDamagedProjectReceipts(t *testing.T) {
	s, db, _, _, lookup := mutationFixture(t)
	ctx := t.Context()
	audio, err := lookup(ctx, "owner", "audio")
	if err != nil {
		t.Fatal(err)
	}
	create := func(op string) (Project, error) {
		return s.CreateProject(ctx, "owner", op, "Synthetic", audio, 1000, document.Content{}, allowProjectMutation)
	}
	saved, err := create("once")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "owner", saved.ID, 0, "remove", lookup, allowProjectMutation); err != nil {
		t.Fatal(err)
	}
	check := func(op string, status int) {
		t.Helper()
		p, err := create(op)
		var problem *fault.Error
		if !errors.As(err, &problem) || problem.Status != status || p.ID != "" {
			t.Errorf("expected %d got %v, ID %s", status, err, p.ID)
		}
	}
	check("once", 410)
	if number(t, db, "SELECT count(*) FROM temp.fpl_session_operation_results WHERE kind='annotation-create'") != 0 {
		t.Fatal("creation body retained after deletion")
	}
	// Earlier releases kept the original result when a task was deleted.
	if _, err := db.Exec("UPDATE project_operation_receipts SET result=? WHERE resource_kind='annotation-create' AND request_id='once'", string(raw)); err != nil {
		t.Fatal(err)
	}
	check("once", 410)
	if _, err := create("corrupt"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE project_operation_receipts SET result=? WHERE resource_kind='annotation-create' AND request_id='corrupt'", string(raw)); err != nil {
		t.Fatal(err)
	}
	check("corrupt", 503)
}

func allowProjectMutation(context.Context) error { return nil }

func TestProjectWriteAuthorizationAndOwnerIsolation(t *testing.T) {
	s, db, files, _, lookup := mutationFixture(t)
	ctx := t.Context()
	audio, err := lookup(ctx, "owner", "audio")
	if err != nil {
		t.Fatal(err)
	}
	create := func(owner string, check func(context.Context) error) (Project, error) {
		return s.CreateProject(ctx, owner, "once", "Synthetic", audio, 1000, document.Content{}, check)
	}
	if _, err := create("owner", nil); err == nil || number(t, db, "SELECT count(*) FROM project_operation_receipts") != 0 {
		t.Fatal("reserved without authorization")
	}
	deny := fault.New(401, "unauthorized", "synthetic")
	checks := 0
	if p, err := create("owner", func(context.Context) error {
		checks++
		if checks == 3 {
			return deny
		}
		return nil
	}); !errors.Is(err, deny) || p.ID != "" {
		t.Fatal("commit after revocation", err)
	}
	if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 0 || number(t, files, "SELECT count(*) FROM asset_prepared_pins") != 0 {
		t.Fatal("incomplete rollback")
	}
	saved, err := create("owner", allowProjectMutation)
	if err != nil {
		t.Fatal(err)
	}
	if other, err := create("other", allowProjectMutation); err == nil || other.ID != "" {
		t.Fatal("foreign project or receipt disclosed")
	}
	if again, err := create("owner", allowProjectMutation); err != nil || again.ID != saved.ID {
		t.Fatal("owner receipt lost", err)
	}
	if number(t, files, "SELECT count(*) FROM asset_reference_pins") != 1 || number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 1 {
		t.Fatal("unexpected project or pin count")
	}
}
