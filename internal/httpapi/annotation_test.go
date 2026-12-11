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

	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
)

type authority struct{}

func (authority) ApplicationID() string { return "dsh-audio-annotation" }
func (authority) Exchange(context.Context, string) (client.Credentials, error) {
	return client.Credentials{Token: "synthetic-session"}, nil
}
func (authority) Introspect(context.Context, string) (client.Session, error) {
	sum := sha256.Sum256([]byte("synthetic-session"))
	return client.Session{Account: protocol.Account{ID: "canonical-owner", Username: "tester", DisplayName: "Tester", Role: "user", Active: true}, ID: hex.EncodeToString(sum[:]), Expires: time.Now().Add(time.Hour).Unix()}, nil
}
func (authority) Revoke(context.Context, string) error { return nil }
func (authority) Directory(_ context.Context, owner string, ids, names []string) (client.Directory, error) {
	return client.Directory{Caller: client.DirectoryCaller{DirectoryAccount: client.DirectoryAccount{ID: owner, Active: true}, PlatformRole: "user"}, Profiles: []client.DirectoryAccount{}}, nil
}
func TestGoHTTPDocumentWorkflowAndConflictProtection(t *testing.T) {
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
	defer db.Close()
	for _, query := range []string{
		`INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms) VALUES('project','legacy-owner','audio','Synthetic',2000)`,
		`INSERT INTO audio_annotation_documents(project_id,speakers,segments) VALUES('project','[{"id":"s1","name":"Alice","color":"#28B8A7"}]','[{"id":"seg1","start_ms":0,"end_ms":2000,"speaker_id":"s1","text":"original"}]')`,
		`INSERT INTO audio_annotation_waveforms(project_id,duration_ms) VALUES('project',2000)`,
	} {
		if _, err := db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	api := http.NewServeMux()
	(Annotation{Store: storage.New(db), Audio: func(context.Context, string, string) (storage.SourceAudio, error) {
		return storage.SourceAudio{ID: "audio", DisplayName: "Audio", OriginalFilename: "test.wav", MIMEType: "audio/wav", ByteSize: 10}, nil
	}}).Install(api)
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9365", CoreOrigin: "http://127.0.0.1:19310", Core: authority{}, SessionSecret: []byte(strings.Repeat("s", 32)), OwnerAliases: map[string]string{"canonical-owner": "legacy-owner"}})
	if err != nil {
		t.Fatal(err)
	}
	handler := host.Handler(api)
	cookies := []*http.Cookie{}
	csrf := ""
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:9365"+path, strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:9365")
		r.Header.Set("X-CSRF-Token", csrf)
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	const doc = "/v1/audio-annotation/projects/project/document"
	if w := call("GET", doc, ""); w.Code != 401 {
		t.Fatal("anonymous document read", w.Code)
	}
	login := call("POST", "/v1/app/login", "{}")
	if login.Code != 200 {
		t.Fatal("login bootstrap", login.Code)
	}
	state := login.Result().Cookies()[0]
	cookies = append(cookies, state)
	w := call("POST", "/v1/app/session", `{"ticket":"synthetic-code","state":"`+state.Value+`"}`)
	if w.Code != 200 {
		t.Fatal("session exchange", w.Code)
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge >= 0 {
			cookies = append(cookies, cookie)
		}
		if strings.HasSuffix(cookie.Name, "_csrf") {
			csrf = cookie.Value
		}
	}
	w = call("GET", doc, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "original") {
		t.Fatal("Go document load", w.Code, w.Body.String())
	}
	body := `{"expected_revision":0,"request_id":"once","operations":[{"action":"update","entity":"segment","id":"seg1","value":{"text":"changed"}}]}`
	for range 2 {
		w = call("POST", doc+"/operations", body)
		if w.Code != 200 {
			t.Fatal("Go operation/replay", w.Code, w.Body.String())
		}
	}
	w = call("PUT", doc, `{"expected_revision":0,"speakers":[],"segments":[]}`)
	var problem struct {
		Code            string          `json:"code"`
		CurrentRevision int64           `json:"current_revision"`
		Current         json.RawMessage `json:"current"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if w.Code != 409 || problem.Code != "revision_conflict" || problem.CurrentRevision != 1 || !strings.Contains(string(problem.Current), "changed") {
		t.Fatal("stale save lost current document", w.Code, w.Body.String())
	}
	w = call("GET", "/v1/audio-annotation/projects/project/export?expected_revision=1&format=srt", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Alice：changed") || !strings.Contains(w.Body.String(), "00:00:00,000 --> 00:00:02,000") {
		t.Fatal("SRT export", w.Code, w.Body.String())
	}
	w = call("GET", "/v1/audio-annotation/projects/project/export?expected_revision=0&format=json", "")
	if w.Code != 409 {
		t.Fatal("stale export accepted", w.Code)
	}
}
