package media

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/schema"
)

func TestOwnedOriginalReadsAndUnsafePaths(t *testing.T) {
	ctx := context.Background()
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.Chmod(root, 0700)
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.ExecContext(ctx, `INSERT INTO visual_assets(id,owner_user_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('audio','owner','test.wav','Test','blob',2,'audio','audio/wav',3,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')`)
	if err != nil {
		t.Fatal(err)
	}
	assetRoot := filepath.Join(root, "assets")
	path := filepath.Join(assetRoot, "accounts", "owner", "library", "assets", "blob")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := New(ctx, db, assetRoot)
	if err != nil {
		t.Fatal(err)
	}
	f, a, err := s.Content(ctx, "owner", "audio")
	if err != nil || a.ByteSize != 3 {
		t.Fatal("owned original", err)
	}
	f.Close()
	if _, err := s.Describe(ctx, "other-owner", "audio"); err == nil {
		t.Fatal("cross-owner metadata read")
	}
	if _, err := db.ExecContext(ctx, "UPDATE visual_assets SET owner_user_id='../escape' WHERE id='audio'"); err != nil {
		t.Fatal(err)
	}
	if f, _, err := s.Content(ctx, "../escape", "audio"); err == nil {
		f.Close()
		t.Fatal("owner path traversal")
	}
	if _, err := db.ExecContext(ctx, "UPDATE visual_assets SET owner_user_id='owner' WHERE id='audio'"); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.WriteFile(outside, []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	os.Remove(path)
	if err := os.Symlink(outside, path); err != nil {
		t.Fatal(err)
	}
	if f, _, err := s.Content(ctx, "owner", "audio"); err == nil {
		f.Close()
		t.Fatal("symlink original read")
	}
}
