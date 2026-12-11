package storage

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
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
			p, err := s.CreateProject(ctx, "owner", "once", "Synthetic", audio, 1000, document.Content{})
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
	if _, err := s.CreateProject(ctx, "owner", "once", "Different", audio, 1000, document.Content{}); err == nil {
		t.Fatal("same operation reused for changed title")
	}
	if err := s.DeleteProject(ctx, "other-owner", id, 0, "delete", lookup); err == nil {
		t.Fatal("cross-owner project deletion")
	}
	if err := s.DeleteProject(ctx, "owner", id, 1, "stale-delete", lookup); err == nil {
		t.Fatal("stale project deletion")
	}
	if err := s.DeleteProject(ctx, "owner", id, 0, "delete", lookup); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProject(ctx, "owner", id, 0, "delete", lookup); err != nil {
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
	if _, err := s.CreateProject(ctx, "owner", "failed", "Synthetic", audio, 1000, document.Content{}); err == nil {
		t.Fatal("rejected project creation accepted")
	}
	if number(t, db, "SELECT count(*) FROM audio_annotation_projects") != 0 || number(t, files, "SELECT count(*) FROM asset_prepared_pins") != 0 || number(t, files, "SELECT count(*) FROM visual_assets") != 1 {
		t.Fatal("rollback lost business/asset protection")
	}
}
