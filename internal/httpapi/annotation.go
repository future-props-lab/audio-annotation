package httpapi

import (
	"encoding/json"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/media"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/audio-annotation/internal/transcription"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

type Annotation struct {
	Store                *storage.Store
	Audio                storage.LookupAudio
	Files                *media.Store
	Tools                mediatools.Tools
	Staging              string
	Transcription        *transcription.Service
	TranscriptionImports TranscriptionSource
}

var timeZero = time.Time{}

type endpoint func(http.ResponseWriter, *http.Request) error

func handle(next endpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := next(w, r); err != nil {
			fault.WriteProblem(w, r, err)
		}
	}
}
func principal(r *http.Request, writing bool) (apphost.Principal, error) {
	p, err := apphost.Current(r.Context())
	if err != nil {
		return p, err
	}
	if !slices.Contains(p.Actor.Scopes, "studio:private_read") || (writing && !slices.Contains(p.Actor.Scopes, "studio:write")) {
		return p, fault.New(403, "forbidden", "当前授权不能操作此内容")
	}
	return p, nil
}
func expected(r *http.Request) (int64, error) {
	v, err := strconv.ParseInt(r.URL.Query().Get("expected_revision"), 10, 64)
	if err != nil || v < 0 {
		return 0, fault.New(422, "validation_error", "需要有效的内容修订版本")
	}
	return v, nil
}
func (a Annotation) Install(mux *http.ServeMux) {
	a.installWrites(mux)
	a.installTranscription(mux)
	a.installTranscriptionImport(mux)
	const base = "/v1/audio-annotation/projects"
	mux.HandleFunc("GET "+base, handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		rows, err := a.Store.Projects(r.Context(), p.OwnerID, r.URL.Query().Get("query"), a.Audio)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, map[string]any{"items": rows})
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		v, err := a.Store.Project(r.Context(), p.OwnerID, r.PathValue("project"), a.Audio)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("PATCH "+base+"/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			Title    string `json:"title"`
			Expected *int64 `json:"expected_revision"`
		}](w, r, 16384)
		if err != nil {
			return err
		}
		if body.Expected == nil {
			return fault.New(422, "validation_error", "需要任务修订版本")
		}
		v, err := a.Store.Rename(r.Context(), p.OwnerID, r.PathValue("project"), body.Title, *body.Expected, a.Audio, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}/document", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		v, err := a.Store.Document(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("PUT "+base+"/{project}/document", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[document.Put](w, r, 16<<20)
		if err != nil {
			return err
		}
		v, err := a.Store.PutDocument(r.Context(), p.OwnerID, r.PathValue("project"), body, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("POST "+base+"/{project}/document/operations", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[document.Batch](w, r, 16<<20)
		if err != nil {
			return err
		}
		v, err := a.Store.EditDocument(r.Context(), p.OwnerID, r.PathValue("project"), body, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}/waveform", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		v, err := a.Store.Waveform(r.Context(), p.OwnerID, r.PathValue("project"))
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("PUT "+base+"/{project}/waveform", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			document.Waveform
			Expected *int64 `json:"expected_revision"`
		}](w, r, 2<<20)
		if err != nil {
			return err
		}
		if body.Expected == nil {
			return fault.New(422, "validation_error", "需要波形修订版本")
		}
		v, err := a.Store.PutWaveform(r.Context(), p.OwnerID, r.PathValue("project"), *body.Expected, body.Waveform, p.Refresh)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, v)
		return nil
	}))
	mux.HandleFunc("GET "+base+"/{project}/export", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		revision, err := expected(r)
		if err != nil {
			return err
		}
		format := r.URL.Query().Get("format")
		if format == "" {
			format = "json"
		}
		if format != "json" && format != "srt" {
			return fault.New(422, "validation_error", "导出格式无效")
		}
		project, err := a.Store.Project(r.Context(), p.OwnerID, r.PathValue("project"), a.Audio)
		if err != nil {
			return err
		}
		content, err := a.Store.Document(r.Context(), p.OwnerID, project.ID)
		if err != nil {
			return err
		}
		if content.Revision != revision {
			return fault.Revision(revision, content.Revision, content)
		}
		var data []byte
		kind, filename := "application/json", project.ID+".annotation.json"
		if format == "srt" {
			data, err = document.SRT(content.Content, project.Duration)
			kind = "application/x-subrip"
			filename = project.ID + ".srt"
		} else {
			data, err = json.Marshal(map[string]any{"kind": "future-props-audio-annotation", "schema_version": "1.0", "exported_at": time.Now().UTC().Truncate(time.Microsecond).Format("2006-01-02T15:04:05.000000Z"), "project": map[string]any{"title": project.Title, "duration_ms": project.Duration, "source": map[string]any{"asset_id": project.AssetID, "display_name": project.AssetDisplayName, "original_filename": project.OriginalFilename, "mime_type": project.MIMEType, "byte_size": project.ByteSize}}, "speakers": content.Speakers, "custom_emotions": content.Emotions, "segments": content.Segments})
		}
		if err != nil {
			return err
		}
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
		w.WriteHeader(200)
		_, err = w.Write(data)
		return err
	}))
}
