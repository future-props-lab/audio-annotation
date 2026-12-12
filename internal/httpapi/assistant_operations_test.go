package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

func TestAssistantProjectReadsUseOwnerAndRejectWrites(t *testing.T) {
	mux := http.NewServeMux()

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err = schema.Initialize(t.Context(), root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(t.Context(), root, "annotation")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, sql := range []string{
		`INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms) VALUES('own','legacy','audio','Needle',1000),('other','another','private','Foreign',1000)`,
		`INSERT INTO audio_annotation_documents(project_id,speakers,segments) VALUES('own','[]','[]')`,
		`INSERT INTO audio_annotation_waveforms(project_id,duration_ms) VALUES('own',1000)`,
	} {
		if _, err := db.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	(Annotation{Store: storage.New(db), Audio: func(_ context.Context, owner, asset string) (storage.SourceAudio, error) {
		if owner != "legacy" || asset != "audio" {
			t.Fatal("unowned audio lookup")
		}
		return storage.SourceAudio{ID: asset, DisplayName: "Audio", OriginalFilename: "sample.wav", MIMEType: "audio/wav", ByteSize: 10}, nil
	}}).Install(mux)
	ownID, foreignID := "own", "other"

	peers := apphost.NewPeerRoutes(root)
	if err := InstallAssistantOperations(mux, peers); err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:9365"
	host, err := apphost.New(apphost.Config{Origin: origin, CoreOrigin: "http://127.0.0.1:19310", Core: authority{}, SessionSecret: []byte(strings.Repeat("s", 32)), PeerRoutes: peers, OwnerAliases: map[string]string{"canonical-owner": "legacy"}})
	if err != nil {
		t.Fatal(err)
	}
	handler := host.Handler(mux)
	var cookies []*http.Cookie
	call := func(method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		for _, cookie := range cookies {
			req.AddCookie(cookie)
			if strings.HasSuffix(cookie.Name, "_csrf") {
				req.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d want %d", path, w.Code, want)
		}
		return w
	}
	const path = "/v1/amadeus/operations"
	call("GET", path, "", 401)
	cookies = call("POST", "/v1/app/login", "{}", 200).Result().Cookies()
	cookies = call("POST", "/v1/app/session", `{"ticket":"synthetic-ticket","state":"`+cookies[0].Value+`"}`, 200).Result().Cookies()
	var catalog struct {
		Items []apphost.OperationDescriptor `json:"items"`
	}
	if err = json.Unmarshal(call("GET", path, "", 200).Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Items) != 2 {
		t.Fatalf("unexpected operation count: %d", len(catalog.Items))
	}
	for _, item := range catalog.Items {
		if item.Method != "GET" || item.Resource != "annotation" {
			t.Fatalf("unexpected capability %s", item.ID)
		}
	}
	check := func(operation, args string, want int, fragment string) {
		t.Helper()
		w := call("POST", path+"/read", `{"operation":"`+operation+`","arguments":`+args+`}`, want)
		if !strings.Contains(w.Body.String(), fragment) || strings.Contains(w.Body.String(), "Foreign") {
			t.Fatalf("unexpected %s result: %s", operation, w.Body.String())
		}
	}
	check("annotation.list_projects", "{}", 200, "Needle")
	check("annotation.list_projects", `{"query":{"query":"no-match"}}`, 200, `"items":[]`)
	check("annotation.list_projects", `{"query":{"query":"Needle"}}`, 200, "Needle")
	check("annotation.get_project", `{"path_params":{"project_id":"`+ownID+`"}}`, 200, "Needle")
	check("annotation.get_project", `{"path_params":{"project_id":"`+foreignID+`"}}`, 404, "not_found")
	check("annotation.list_projects", `{"query":{"owner_id":"another"}}`, 422, "invalid_arguments")
	check("annotation.list_projects", `{"body":{"title":"side effect"}}`, 422, "invalid_arguments")
	check("annotation.create_project", "{}", 422, "unsupported_tool")
}
