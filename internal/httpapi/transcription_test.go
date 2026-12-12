package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/future-props-lab/audio-annotation/internal/media"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/audio-annotation/internal/transcription"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
)

// No provider or network. Use the real dispatch database for all transitions.
type recognitionCore struct {
	models, resolutions, uploads, submits, lookups, reads, cancels int
	unavailable, lost, hidden, revoked, lostUpload                 bool
	revokeAt                                                       string
	stop                                                           context.CancelFunc
	task                                                           protocol.Task
	content                                                        []byte
}

func (c *recognitionCore) ApplicationID() string { return "dsh-audio-annotation" }
func (c *recognitionCore) ModelOptions(context.Context, string) (protocol.ModelOptions, error) {
	c.models++
	models := protocol.ModelOptions{Models: []protocol.ApplicationModel{{ID: "model", ConnectionID: "conn", Model: "speech"}}}
	if !c.unavailable {
		models.Transcription.Items = []protocol.TranscriptionModel{{ID: "model"}}
	}
	return models, nil
}
func (c *recognitionCore) TranscriptionParameters(_ context.Context, _ string, in protocol.TranscriptionParameterRequest) (protocol.TranscriptionResolution, error) {
	c.resolutions++
	if c.revokeAt == "resolve" {
		c.revoked = true
	}
	return protocol.TranscriptionResolution{Parameters: map[string]any{"language": "zh-CN", "target_language": in.Parameters["target_language"]}}, nil
}
func (c *recognitionCore) PutResource(_ context.Context, _, name, mime string, b []byte) (protocol.Resource, error) {
	c.uploads++
	if c.lostUpload {
		return protocol.Resource{}, errors.New("upload acknowledgement lost")
	}
	c.content = bytes.Clone(b)
	sum := sha256.Sum256(b)
	return protocol.Resource{ID: "resource", ApplicationID: c.ApplicationID(), Name: name, MIMEType: mime, SHA256: hex.EncodeToString(sum[:]), ByteSize: int64(len(b))}, nil
}
func (c *recognitionCore) FindResource(context.Context, string, string, string, string, int64) (*protocol.Resource, error) {
	c.lookups++
	return nil, nil
}

func (c *recognitionCore) Submit(_ context.Context, _ string, in protocol.Execution) (protocol.Task, error) {
	c.submits++
	if c.revokeAt == "submit" {
		c.revoked = true
	}
	c.task = protocol.Task{ID: "task", Request: in, Status: "completed", Result: json.RawMessage(`{"text":"  转写完成  "}`)}
	if c.lost {
		return protocol.Task{}, errors.New("acknowledgement lost")
	}
	return c.task, nil
}
func (c *recognitionCore) FindTask(_ context.Context, _, session, id string) (*protocol.Task, error) {
	c.lookups++
	if c.hidden || session != c.task.Request.SessionID || id != c.task.Request.RequestID {
		return nil, nil
	}
	return &c.task, nil
}
func (c *recognitionCore) Task(context.Context, string, string) (protocol.Task, error) {
	c.reads++
	if c.revokeAt == "poll" {
		c.revoked = true
	}
	if c.stop != nil {
		c.stop()
		return protocol.Task{Status: "running"}, nil
	}
	return c.task, nil
}
func (c *recognitionCore) CancelTask(context.Context, string, string) (protocol.Task, error) {
	c.cancels++
	return protocol.Task{}, errors.New("unexpected cancellation")
}

type refreshAuthority struct {
	checks, changeSessionAt int
	blocked                 atomic.Bool
	authority
	core *recognitionCore
}

func (a *refreshAuthority) Introspect(ctx context.Context, token string) (client.Session, error) {
	s, err := a.authority.Introspect(ctx, token)
	a.checks++
	if a.checks == a.changeSessionAt {
		s.ID = "other-session"
	}
	if a.blocked.Load() || a.core.revoked {
		s.Account.Active = false
	}
	return s, err
}

func sampleWAV() []byte {
	// One second of synthetic 16 kHz mono 16-bit PCM.
	data := make([]byte, 44+32000)
	copy(data, "RIFF")
	binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
	copy(data[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(data[16:], 16)
	binary.LittleEndian.PutUint16(data[20:], 1)
	binary.LittleEndian.PutUint16(data[22:], 1)
	binary.LittleEndian.PutUint32(data[24:], 16000)
	binary.LittleEndian.PutUint32(data[28:], 32000)
	binary.LittleEndian.PutUint16(data[32:], 2)
	binary.LittleEndian.PutUint16(data[34:], 16)
	copy(data[36:], "data")
	binary.LittleEndian.PutUint32(data[40:], 32000)
	return data
}

type transcriptionRig struct {
	auth         *refreshAuthority
	db           *sql.DB
	root, source string
	core         *recognitionCore
	service      *transcription.Service
	handler      http.Handler
	cookies      []*http.Cookie
	csrf         string
}

func (h *transcriptionRig) reopen(t *testing.T) {
	t.Helper()
	if h.service.Store != nil {
		if err := h.service.Store.Close(); err != nil {
			t.Fatal(err)
		}
	}
	store, err := dispatch.Open(t.Context(), h.root)
	if err != nil {
		t.Fatal(err)
	}
	h.service.Store = store
}
func newTranscriptionRig(t *testing.T) *transcriptionRig {
	t.Helper()
	ctx := t.Context()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := schema.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := dispatch.Initialize(ctx, root); err != nil {
		t.Fatal(err)
	}
	db, err := schema.Open(ctx, root, "annotation")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, sql := range []string{
		`INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms) VALUES('project','legacy-owner','audio','Synthetic',1000)`,
		`INSERT INTO audio_annotation_documents(project_id,speakers,segments) VALUES('project','[{"id":"s1","name":"Alice","color":"#28B8A7"}]','[{"id":"seg1","start_ms":100,"end_ms":600,"speaker_id":"s1","text":"original"}]')`,
		`INSERT INTO audio_annotation_waveforms(project_id,duration_ms) VALUES('project',1000)`,
	} {
		if _, err := db.ExecContext(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	library, err := schema.Open(ctx, root, "assets")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { library.Close() })
	audio := sampleWAV()
	_, err = library.ExecContext(ctx, `INSERT INTO visual_assets(id,owner_user_id,original_filename,display_name,storage_key,storage_version,media_kind,mime_type,byte_size,revision,created_at,updated_at) VALUES('audio','legacy-owner','test.wav','Test','blob',2,'audio','audio/wav',?,0,'2026-01-01 00:00:00','2026-01-01 00:00:00')`, len(audio))
	if err != nil {
		t.Fatal(err)
	}
	assetRoot := filepath.Join(root, "assets")
	source := filepath.Join(assetRoot, "accounts", "legacy-owner", "library", "assets", "blob")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, audio, 0600); err != nil {
		t.Fatal(err)
	}
	files, err := media.New(ctx, library, assetRoot)
	if err != nil {
		t.Fatal(err)
	}
	core := &recognitionCore{}
	h := &transcriptionRig{db: db, auth: &refreshAuthority{core: core}, root: root, source: source, core: core, service: &transcription.Service{Core: core}}
	h.reopen(t)
	t.Cleanup(func() { h.service.Store.Close() })
	api := http.NewServeMux()
	store := storage.New(db)
	store.References, err = retention.New(db, files, "annotation_reference_mutations", "annotation")
	if err != nil {
		t.Fatal(err)
	}
	(Annotation{Store: store, Audio: func(context.Context, string, string) (storage.SourceAudio, error) {
		return storage.SourceAudio{ID: "audio", DisplayName: "Audio", OriginalFilename: "test.wav", MIMEType: "audio/wav", ByteSize: int64(len(audio))}, nil
	}, Files: files, Staging: root, Tools: mediatools.Discover(), Transcription: h.service}).Install(api)
	host, err := apphost.New(apphost.Config{Origin: "http://127.0.0.1:9365", CoreOrigin: "http://127.0.0.1:19310", Core: h.auth, SessionSecret: []byte(strings.Repeat("s", 32)), OwnerAliases: map[string]string{"canonical-owner": "legacy-owner"}})
	if err != nil {
		t.Fatal(err)
	}
	h.handler = host.Handler(api)
	login := h.post(ctx, "/v1/app/login", "", "application/json", strings.NewReader("{}"))
	if login.Code != 200 {
		t.Fatal(login.Body.String())
	}
	h.cookies = login.Result().Cookies()
	session := h.post(ctx, "/v1/app/session", "", "application/json", strings.NewReader(`{"ticket":"test","state":"`+h.cookies[0].Value+`"}`))
	if session.Code != 200 {
		t.Fatal(session.Body.String())
	}
	for _, cookie := range session.Result().Cookies() {
		if cookie.MaxAge >= 0 {
			h.cookies = append(h.cookies, cookie)
		}
		if strings.HasSuffix(cookie.Name, "_csrf") {
			h.csrf = cookie.Value
		}
	}
	return h
}
func (h *transcriptionRig) post(ctx context.Context, path, op, kind string, body io.Reader) *httptest.ResponseRecorder {
	return h.request(ctx, "POST", path, kind, body, op)
}
func (h *transcriptionRig) request(ctx context.Context, method, path, kind string, body io.Reader, ops ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(ctx, method, "http://127.0.0.1:9365"+path, body)
	r.Header.Set("Origin", "http://127.0.0.1:9365")
	r.Header.Set("X-CSRF-Token", h.csrf)
	for _, op := range ops {
		r.Header.Add("X-FPL-Operation-ID", op)
	}
	r.Header.Set("Content-Type", kind)
	for _, cookie := range h.cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.handler.ServeHTTP(w, r)
	return w
}

const transcriptionBase = "/v1/audio-annotation/projects/project/"

func (h *transcriptionRig) upload(t *testing.T, ctx context.Context, op string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	form := multipart.NewWriter(&b)
	for key, value := range map[string]string{"segment_id": "seg1", "start_ms": "100", "end_ms": "600", "model_id": "model", "language_tag": "zh", "target_language_tag": "en"} {
		if err := form.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	file, err := form.CreateFormFile("upload", "segment.wav")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return h.post(ctx, transcriptionBase+"segment-transcriptions", op, form.FormDataContentType(), &b)
}
func (h *transcriptionRig) saved(t *testing.T, op, body string) *httptest.ResponseRecorder {
	return h.post(t.Context(), transcriptionBase+"segments/seg1/transcribe-saved", op, "application/json", strings.NewReader(body))
}

func TestTranscriptionUploadReconcilesLostSubmitAfterRestart(t *testing.T) {
	h := newTranscriptionRig(t)
	c := h.core
	c.lost = true
	c.hidden = true
	upload := func(data []byte, want int) string {
		t.Helper()
		w := h.upload(t, t.Context(), "attempt-1", data)
		if w.Code != want || w.Header().Get("X-FPL-Operation-ID") != "attempt-1" {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	data := sampleWAV()
	upload(data, 503)
	h.reopen(t)
	c.unavailable = true
	upload(data, 503)
	c.hidden = false
	response := upload(data, 200)
	var result map[string]any
	if err := json.Unmarshal([]byte(response), &result); err != nil || result["text"] != "转写完成" || result["requested_language"] != "zh" || result["resolved_language"] != "zh-CN" || result["requested_target_language"] != "en" || result["resolved_target_language"] != "en" || result["log_id"] != "task" {
		t.Fatal(response, err)
	}
	h.reopen(t)
	if upload(data, 200) != response {
		t.Fatal("cached response changed")
	}
	data[44]++
	upload(data, 409)
	if c.models != 1 || c.resolutions != 1 || c.submits != 1 || c.uploads != 1 || c.lookups != 2 || c.reads != 1 {
		t.Fatal("replayed work", c.models, c.resolutions, c.submits, c.uploads, c.lookups, c.reads)
	}
	record, err := h.service.Store.Get(t.Context(), "legacy-owner", c.task.Request.RequestID)
	if err != nil {
		t.Fatal(err)
	}
	// Captured from the original HTTP implementation, before extracting the service.
	if record.ID != "42ebba94-e82f-5812-b0de-9bf593cd7a71" || record.Fingerprint != "a70b81486b9d57cd0402935b935451db89e1f86e53c7a04c5e9d1a8fc10cf2d9" ||
		record.Envelope.Request.SessionID != "annotation-transcription" || record.Envelope.Request.Capability != "speech_recognition" {
		t.Fatal("pre-migration request identity changed", record.ID, record.Fingerprint)
	}
}
func TestTranscriptionSavedRespectsRevisionAndRechecksAuthority(t *testing.T) {
	if mediatools.Discover().FFmpeg == "" {
		t.Skip("configure FPL_MEDIA_ENGINE_TOOL_DIRECTORY for saved-segment cropping")
	}
	h := newTranscriptionRig(t)
	const body = `{"expected_revision":0,"model_id":"model","language":"zh","target_language":"en"}`
	if w := h.saved(t, "attempt-2", strings.Replace(body, ":0", ":1", 1)); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	h.core.revoked = true
	if w := h.saved(t, "attempt-2", body); w.Code != 401 {
		t.Fatal(w.Code, w.Body.String())
	}
	if h.core.models != 0 || h.core.uploads != 0 {
		t.Fatal("unauthorized request reached model")
	}
	h.core.revoked = false
	for range 2 {
		w := h.saved(t, "attempt-2", body)
		if w.Code != 200 || w.Header().Get("X-FPL-Operation-ID") != "attempt-2" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if h.core.submits != 1 || h.core.uploads != 1 || len(h.core.content) < 16000 || len(h.core.content) > 16384 || !bytes.HasPrefix(h.core.content, []byte("RIFF")) {
		t.Fatal("unexpected clip or replay", len(h.core.content))
	}
	if b, err := os.ReadFile(h.source); err != nil || !bytes.Equal(b, sampleWAV()) {
		t.Fatal("original changed", err)
	}
}
func TestTranscriptionUploadRejectsUnauthorizedOrUnavailableModel(t *testing.T) {
	h := newTranscriptionRig(t)
	h.core.revoked = true
	if w := h.upload(t, t.Context(), "attempt-3", sampleWAV()); w.Code != 401 {
		t.Fatal(w.Code, w.Body.String())
	}
	h.core.revoked = false
	h.core.unavailable = true
	if w := h.upload(t, t.Context(), "attempt-3", sampleWAV()); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	if h.core.models != 1 || h.core.resolutions != 0 || h.core.uploads != 0 || h.core.submits != 0 {
		t.Fatal("rejected request dispatched")
	}
}
func TestTranscriptionCancellationStopsOnlyWaiting(t *testing.T) {
	h := newTranscriptionRig(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	h.core.stop = cancel
	if w := h.upload(t, ctx, "attempt-4", sampleWAV()); w.Code == 200 || !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal(w.Code, w.Body.String())
	}
	h.core.stop = nil
	h.reopen(t)
	if w := h.upload(t, t.Context(), "attempt-4", sampleWAV()); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if h.core.uploads != 1 || h.core.submits != 1 || h.core.cancels != 0 || h.core.reads != 2 {
		t.Fatal("cancelled or repeated provider task")
	}
}

func TestTranscriptionMissingUploadReceiptDoesNotReplay(t *testing.T) {
	h := newTranscriptionRig(t)
	h.core.lostUpload = true
	for range 2 {
		if w := h.upload(t, t.Context(), "lost-upload", sampleWAV()); w.Code != 503 || !strings.Contains(w.Body.String(), "dispatch_unconfirmed") {
			t.Fatal(w.Code, w.Body.String())
		}
		h.reopen(t)
	}
	if h.core.uploads != 1 || h.core.submits != 0 || h.core.lookups != 1 {
		t.Fatal("unexpected upload retry or task submission")
	}
}

func TestTranscriptionFailedTaskStaysBoundAcrossRestart(t *testing.T) {
	h := newTranscriptionRig(t)
	h.core.lost = true
	if w := h.upload(t, t.Context(), "rejected", sampleWAV()); w.Code != 503 {
		t.Fatal(w.Code, w.Body.String())
	}
	h.core.task.Status = "failed"
	for range 2 {
		h.reopen(t)
		if w := h.upload(t, t.Context(), "rejected", sampleWAV()); w.Code != 502 || !strings.Contains(w.Body.String(), "core_task_failed") {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	if h.core.uploads != 1 || h.core.submits != 1 || h.core.lookups != 1 || h.core.reads != 2 {
		t.Fatal("failed task submitted again")
	}
}

func TestTranscriptionRevocationDuringDispatch(t *testing.T) {
	for _, tc := range []struct {
		stage        string
		sends, reads int
	}{
		{"resolve", 0, 0},
		{"submit", 1, 0},
		{"poll", 1, 1},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			h := newTranscriptionRig(t)
			c := h.core
			c.revokeAt = tc.stage
			send := func() *httptest.ResponseRecorder { return h.upload(t, t.Context(), "attempt-1", sampleWAV()) }
			if w := send(); w.Code != 401 || strings.Contains(w.Body.String(), "转写完成") {
				t.Fatal(w.Code, w.Body.String())
			}
			if c.submits != tc.sends || c.uploads != tc.sends || c.reads != tc.reads {
				t.Fatal(c.submits, c.uploads, c.reads)
			}
			h.reopen(t)
			record, err := h.service.Store.Get(t.Context(), "legacy-owner", "42ebba94-e82f-5812-b0de-9bf593cd7a71")
			if tc.sends == 0 {
				var public *fault.Error
				if !errors.As(err, &public) || public.Status != 404 {
					t.Fatal("pre-dispatch denial left a receipt", record.Status, err)
				}
			} else if err != nil || record.Status != "bound" || record.TaskID != "task" || string(record.Envelope.Value) != "null" {
				t.Fatal("expected a recoverable task without a published result", record.Status, err)
			}
			c.revoked = false
			c.revokeAt = ""
			if w := send(); w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			if c.submits != 1 || c.uploads != 1 || c.cancels != 0 {
				t.Fatal("replayed or cancelled work", c.submits, c.uploads, c.cancels)
			}
		})
	}
}
