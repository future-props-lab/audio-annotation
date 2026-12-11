package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"regexp"
	"strconv"
	"unicode/utf8"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

type TranscriptionCore interface {
	dispatch.Core
	ModelOptions(context.Context, string) (protocol.ModelOptions, error)
	TranscriptionParameters(context.Context, string, protocol.TranscriptionParameterRequest) (protocol.TranscriptionResolution, error)
	TranscriptionSource(context.Context, string, string) (protocol.TranscriptionSource, error)
	ResourceBytes(context.Context, string, protocol.Resource, int64) ([]byte, error)
}
type Transcription struct {
	Store *dispatch.Store
	Core  TranscriptionCore
}
type transcriptionInput struct {
	Project  string  `json:"project"`
	Segment  string  `json:"segment"`
	Start    int64   `json:"start_ms"`
	End      int64   `json:"end_ms"`
	ModelID  string  `json:"model_id"`
	Language *string `json:"language"`
	Target   *string `json:"target_language"`
	SHA256   string  `json:"sha256"`
	Bytes    int64   `json:"byte_size"`
	Revision *int64  `json:"expected_revision"`
}
type transcriptionResult struct {
	Text              string  `json:"text"`
	ModelID           string  `json:"model_id"`
	RequestedLanguage *string `json:"requested_language"`
	ResolvedLanguage  string  `json:"resolved_language"`
	RequestedTarget   *string `json:"requested_target_language"`
	ResolvedTarget    *string `json:"resolved_target_language"`
	LogID             string  `json:"log_id"`
}

var segmentID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
var attemptID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (t *Transcription) execute(ctx context.Context, p apphost.Principal, op string, input transcriptionInput, b []byte) (transcriptionResult, error) {
	var result transcriptionResult
	if t == nil || t.Store == nil || t.Core == nil {
		return result, fault.New(503, "transcription_unavailable", "转录组件尚未连接")
	}
	if !attemptID.MatchString(op) || !segmentID.MatchString(input.Segment) || input.Start < 0 || input.End-input.Start < 100 || input.End > 3600000 || utf8.RuneCountInString(input.ModelID) < 1 || utf8.RuneCountInString(input.ModelID) > 36 || (input.Language != nil && utf8.RuneCountInString(*input.Language) > 35) || (input.Target != nil && utf8.RuneCountInString(*input.Target) > 35) {
		return result, fault.New(422, "validation_error", "片段识别参数无效")
	}
	if len(b) < 1 || int64(len(b)) > protocol.MaxTranscriptionBytes {
		return result, fault.New(413, "segment_audio_too_large", "片段音频必须为 1 字节至 10 MiB")
	}
	sum := sha256.Sum256(b)
	input.SHA256 = hex.EncodeToString(sum[:])
	input.Bytes = int64(len(b))
	raw, err := jsonio.PythonJSONCompact(input)
	if err != nil {
		return result, err
	}
	sum = sha256.Sum256(raw)
	fingerprint := hex.EncodeToString(sum[:])
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("annotation-transcription\x00"+p.OwnerID+"\x00"+op)).String()
	record, err := t.Store.Get(ctx, p.OwnerID, id)
	envelope := record.Envelope
	if err != nil {
		var public *fault.Error
		if !errors.As(err, &public) || public.Status != 404 {
			return result, err
		}
		options, err := t.Core.ModelOptions(ctx, p.Token)
		if err != nil {
			return result, err
		}
		var model *protocol.ApplicationModel
		available := false
		for _, v := range options.Transcription.Items {
			if v.ID == input.ModelID {
				available = true
			}
		}
		if available {
			for i := range options.Models {
				if options.Models[i].ID == input.ModelID {
					model = &options.Models[i]
					break
				}
			}
		}
		if model == nil {
			return result, fault.New(409, "model_unavailable", "当前语音识别模型不可用")
		}
		parameters := map[string]any{"language": "auto"}
		if input.Language != nil {
			parameters["language"] = *input.Language
		}
		if input.Target != nil {
			parameters["target_language"] = *input.Target
		}
		resolved, err := t.Core.TranscriptionParameters(ctx, p.Token, protocol.TranscriptionParameterRequest{ModelID: input.ModelID, ByteSize: input.Bytes, Parameters: parameters})
		if err != nil {
			return result, err
		}
		envelope = dispatch.Envelope{Input: dispatch.Input{SHA256: input.SHA256, Bytes: input.Bytes, Name: "segment-" + id + ".wav", MIME: "audio/wav"}, Request: protocol.Execution{ApplicationID: t.Core.ApplicationID(), RequestID: id, SessionID: "annotation-transcription", Kind: "model", Capability: "speech_recognition", ConnectionID: model.ConnectionID, Model: model.Model, Parameters: resolved.Parameters}}
	}
	runner := dispatch.Runner{Store: t.Store, Core: t.Core}
	record, err = runner.Start(ctx, p.Token, p.OwnerID, id, fingerprint, envelope, b)
	if err != nil {
		return result, err
	}
	if record.Status == "completed" {
		err = json.Unmarshal(record.Envelope.Value, &result)
		return result, err
	}
	task, err := runner.Wait(ctx, p.Token, record)
	if err != nil {
		return result, err
	}
	text := textutil.Trim(task.Text)
	if text == "" && len(task.Result) > 0 {
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(task.Result, &v); err != nil {
			return result, err
		}
		text = textutil.Trim(v.Text)
	}
	if utf8.RuneCountInString(text) > 20000 {
		return result, fault.New(502, "transcription_text_too_long", "识别文本超过单个标注片段允许的长度")
	}
	language, _ := record.Envelope.Request.Parameters["language"].(string)
	if language == "" {
		language = "auto"
	}
	var target *string
	if v, ok := record.Envelope.Request.Parameters["target_language"].(string); ok && v != "" {
		target = &v
	}
	result = transcriptionResult{Text: text, ModelID: input.ModelID, RequestedLanguage: input.Language, ResolvedLanguage: language, RequestedTarget: input.Target, ResolvedTarget: target, LogID: task.ID}
	_, err = runner.Complete(ctx, p.OwnerID, id, result)
	return result, err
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
		if err := a.refresh(r, p); err != nil {
			return err
		}
		op := operation(r)
		w.Header().Set("X-FPL-Operation-ID", op)
		result, err := a.Transcription.execute(r.Context(), p, op, transcriptionInput{Project: project.ID, Segment: selected.ID, Start: selected.Start, End: selected.End, ModelID: body.ModelID, Language: body.Language, Target: body.Target, Revision: body.Expected}, b)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, result)
		return nil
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
		if e1 != nil || e2 != nil || start < 0 || end-start < 100 || end > project.Duration {
			return fault.New(422, "segment_out_of_range", "片段时间超出音频时长")
		}
		b, err := io.ReadAll(io.LimitReader(upload, protocol.MaxTranscriptionBytes+1))
		if err != nil {
			return err
		}
		if err := a.refresh(r, p); err != nil {
			return err
		}
		op := operation(r)
		w.Header().Set("X-FPL-Operation-ID", op)
		result, err := a.Transcription.execute(r.Context(), p, op, transcriptionInput{Project: project.ID, Segment: r.FormValue("segment_id"), Start: start, End: end, ModelID: r.FormValue("model_id"), Language: optional(r.FormValue("language_tag")), Target: optional(r.FormValue("target_language_tag"))}, b)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, result)
		return nil
	}))
}
