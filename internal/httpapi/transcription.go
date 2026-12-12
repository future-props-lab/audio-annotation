package httpapi

import (
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/transcription"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/google/uuid"
)

// Both routes recheck authority after their potentially long audio read.
func (a Annotation) recognize(w http.ResponseWriter, r *http.Request, p apphost.Principal, input transcription.Input, audio []byte) error {
	check := func() error { return p.Refresh(r.Context()) }
	if err := check(); err != nil {
		return err
	}
	op := r.Header.Get("X-FPL-Operation-ID")
	if op == "" {
		op = uuid.NewString()
	}
	w.Header().Set("X-FPL-Operation-ID", op)
	result, err := a.Transcription.Execute(r.Context(), transcription.Session{OwnerID: p.OwnerID, Token: p.Token, Revalidate: check}, op, input, audio)
	if err != nil {
		return err
	}
	jsonio.Write(w, 200, result)
	return nil
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
func (a Annotation) installTranscription(mux *http.ServeMux) {
	const base = "/v1/audio-annotation/projects/{project}"
	mux.HandleFunc("POST "+base+"/segments/{segment}/transcribe-saved", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			Expected *int64  `json:"expected_revision"`
			ModelID  string  `json:"model_id"`
			Language *string `json:"language"`
			Target   *string `json:"target_language"`
		}](w, r, 16384)
		if err != nil {
			return err
		}
		if body.Expected == nil || *body.Expected < 0 {
			return fault.New(422, "validation_error", "需要有效的文档修订版本")
		}
		project, err := a.Store.Project(r.Context(), p.OwnerID, r.PathValue("project"), a.Audio)
		if err != nil {
			return err
		}
		snapshot, err := a.Store.Document(r.Context(), p.OwnerID, project.ID)
		if err != nil {
			return err
		}
		if snapshot.Revision != *body.Expected {
			return fault.Revision(*body.Expected, snapshot.Revision, snapshot)
		}
		var selected *document.Segment
		for i := range snapshot.Segments {
			if snapshot.Segments[i].ID == r.PathValue("segment") {
				selected = &snapshot.Segments[i]
				break
			}
		}
		if selected == nil {
			return fault.New(404, "not_found", "片段不存在")
		}
		if a.Files == nil {
			return fault.New(503, "media_unavailable", "素材库尚未连接")
		}
		source, _, err := a.Files.Content(r.Context(), p.OwnerID, project.AssetID)
		if err != nil {
			return err
		}
		defer source.Close()
		clip, cleanup, err := a.Tools.Clip(r.Context(), source, a.Staging, selected.Start, selected.End)
		if err != nil {
			return err
		}
		defer cleanup()
		defer clip.Close()
		b, err := io.ReadAll(io.LimitReader(clip, protocol.MaxTranscriptionBytes+1))
		if err != nil {
			return err
		}
		return a.recognize(w, r, p, transcription.Input{
			Project: project.ID, Segment: selected.ID, Start: selected.Start, End: selected.End,
			ModelID: body.ModelID, Language: body.Language, Target: body.Target, Revision: body.Expected,
		}, b)
	}))
	mux.HandleFunc("POST "+base+"/segment-transcriptions", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		project, err := a.Store.Project(r.Context(), p.OwnerID, r.PathValue("project"), a.Audio)
		if err != nil {
			return err
		}
		r.Body = http.MaxBytesReader(w, r.Body, protocol.MaxTranscriptionBytes+(1<<20))
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return fault.New(413, "invalid_segment_audio", "片段上传无效或超过大小限制")
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		for key, values := range r.MultipartForm.Value {
			if len(values) != 1 || (key != "model_id" && key != "segment_id" && key != "start_ms" && key != "end_ms" && key != "language_tag" && key != "target_language_tag") {
				return fault.New(422, "validation_error", "片段上传字段无效")
			}
		}
		if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["upload"]) != 1 {
			return fault.New(422, "invalid_segment_audio", "需要一份 WAV 音频")
		}
		upload, header, err := r.FormFile("upload")
		if err != nil {
			return fault.New(422, "invalid_segment_audio", "需要 WAV 音频")
		}
		defer upload.Close()
		kind, _, err := mime.ParseMediaType(header.Header.Get("Content-Type"))
		if err != nil || (kind != "audio/wav" && kind != "audio/x-wav" && kind != "application/octet-stream") {
			return fault.New(422, "invalid_segment_audio", "片段音频必须为 WAV")
		}
		start, e1 := strconv.ParseInt(r.FormValue("start_ms"), 10, 64)
		end, e2 := strconv.ParseInt(r.FormValue("end_ms"), 10, 64)
		if e1 != nil || e2 != nil || start < 0 || end <= start || end-start < 100 || end > project.Duration {
			return fault.New(422, "segment_out_of_range", "片段时间超出音频时长")
		}
		b, err := io.ReadAll(io.LimitReader(upload, protocol.MaxTranscriptionBytes+1))
		if err != nil {
			return err
		}
		return a.recognize(w, r, p, transcription.Input{
			Project: project.ID, Segment: r.FormValue("segment_id"), Start: start, End: end,
			ModelID: r.FormValue("model_id"), Language: optional(r.FormValue("language_tag")),
			Target: optional(r.FormValue("target_language_tag")),
		}, b)
	}))
}
