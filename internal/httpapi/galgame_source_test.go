package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/future-props-lab/audio-annotation/internal/media"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type sourcePeerAuthority struct {
	authority
	grant    protocol.PeerGrant
	calls    int
	rejectAt int
}

func (a *sourcePeerAuthority) VerifyPeer(_ context.Context, token string) (protocol.PeerGrant, protocol.Account, error) {
	a.calls++
	if token != "synthetic-peer" || a.rejectAt > 0 && a.calls >= a.rejectAt {
		return protocol.PeerGrant{}, protocol.Account{}, &client.Error{Status: 401, Code: "unauthorized", Detail: "ended"}
	}
	return a.grant, protocol.Account{ID: "canonical-owner", Role: "user", Active: true}, nil
}
func TestProviderPeerAnnotationDigestAndExactOriginal(t *testing.T) {
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.Chmod(root, 0700)
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "annotation")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	filesDB, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	defer filesDB.Close()
	for _, query := range []string{`INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms) VALUES('source','legacy-owner','audio','Private title',1000)`, `INSERT INTO audio_annotation_documents(project_id,speakers,segments) VALUES('source','[{"id":"one","name":"Private name","color":"#000000"}]','[{"id":"seg","start_ms":0,"end_ms":1000,"text":"中文","speaker_ids":["one"]}]')`} {
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := filesDB.Exec(`INSERT INTO visual_assets(id,owner_user_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('audio','legacy-owner','record.wav','Recording','blob',2,'audio','audio/wav',3,0,'2026-01-01 00:00:00','2026-01-01 00:00:00'),('unbound','legacy-owner','other.wav','Other','blob2',2,'audio','audio/wav',3,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')`); err != nil {
		t.Fatal(err)
	}
	original := filepath.Join(root, "assets", "accounts", "legacy-owner", "library", "assets", "blob")
	os.MkdirAll(filepath.Dir(original), 0700)
	os.WriteFile(original, []byte("abc"), 0600)
	os.WriteFile(original+"2", []byte("def"), 0600)
	files, err := media.New(ctx, filesDB, filepath.Join(root, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	peers := apphost.NewPeerRoutes(root)
	annotation := Annotation{Store: storage.New(db), Files: files}
	annotation.InstallGalgamePeer(peers)
	authority := &sourcePeerAuthority{}
	sid := "source-session"
	empty := sha256.Sum256(nil)
	sum := sha256.Sum256([]byte("abc"))
	checksum := hex.EncodeToString(sum[:])
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9365", CoreOrigin: "http://127.0.0.1:19310", Core: authority, SessionSecret: []byte(strings.Repeat("s", 32)), OwnerAliases: map[string]string{"canonical-owner": "legacy-owner"}, PeerRoutes: peers})
	if err != nil {
		t.Fatal(err)
	}
	browser := http.NewServeMux()
	annotation.Install(browser)
	handler := host.Handler(browser)
	call := func(path, component string, revoked bool) *httptest.ResponseRecorder {
		authority.calls = 0
		authority.rejectAt = 0
		if revoked {
			authority.rejectAt = 4
		}
		authority.grant = protocol.PeerGrant{Source: "dsh-galgame-workshop", Target: "dsh-audio-annotation", TargetService: "annotation", Actor: protocol.Actor{UserID: "canonical-owner", PlatformRole: "user", AuthKind: "session", Scopes: []string{"studio:private_read"}, SessionID: &sid, Purpose: "studio"}, Method: "GET", Path: path, BodySHA256: hex.EncodeToString(empty[:]), ID: "source-once", Expires: time.Now().Add(time.Minute).Unix(), Assertions: []protocol.ComponentAssertion{{Name: "x-fpl-context", Service: component, Method: "GET", Path: path}}}
		r := httptest.NewRequest("POST", "http://127.0.0.1:9365/__core_peer", http.NoBody)
		r.ContentLength = 0
		r.Header.Set("Authorization", "Bearer synthetic-peer")
		r.Header.Set("X-Core-Peer-Path", path)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	sourcePath := "/_internal/v1/galgame-annotation-source/galgame/source"
	w := call(sourcePath, "annotation", false)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var source storage.GalgameSource
	if json.Unmarshal(w.Body.Bytes(), &source) != nil || len(source.Segments) != 1 || source.Segments[0].Text != "中文" || source.Asset != "audio" {
		t.Fatal("source payload changed")
	}
	if strings.Contains(w.Body.String(), "Private") {
		t.Fatal("unrelated state exposed")
	}
	audioPath := "/_internal/v1/galgame-annotation-audio/galgame/source/audio"
	w = call(audioPath, "assets", false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), checksum) {
		t.Fatal("original digest", w.Code, w.Body.String())
	}
	w = call(audioPath+"/original/"+checksum, "assets", false)
	if w.Code != 200 || w.Body.String() != "abc" || w.Header().Get("Content-Length") != "3" {
		t.Fatal("exact original", w.Code, w.Body.String())
	}
	for _, sample := range []struct {
		path, component string
		code            int
	}{{sourcePath, "assets", 403}, {"/_internal/v1/galgame-annotation-source/galgame/missing", "annotation", 404}, {"/_internal/v1/galgame-annotation-audio/galgame/source/unbound", "assets", 404}, {audioPath + "/original/" + strings.Repeat("b", 64), "assets", 409}} {
		w = call(sample.path, sample.component, false)
		if w.Code != sample.code {
			t.Fatal("invalid peer read", w.Code, sample.code, w.Body.String())
		}
	}
	w = call(audioPath+"/original/"+checksum, "assets", true)
	if w.Code != 401 || strings.Contains(w.Body.String(), "abc") {
		t.Fatal("revocation after hash published original", w.Code, w.Body.String())
	}
	r := httptest.NewRequest("GET", "http://127.0.0.1:9365"+sourcePath, nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("peer-only capability exposed as browser route", w.Code)
	}
	if _, err := db.Exec(`UPDATE audio_annotation_projects SET owner_user_id='someone-else' WHERE id='source'`); err != nil {
		t.Fatal(err)
	}
	w = call(audioPath, "assets", false)
	if w.Code != 404 {
		t.Fatal("foreign project original exposed", w.Code)
	}
}
