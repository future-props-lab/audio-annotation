// Package transcription resolves speech recognition requests against durable
// dispatch receipts. The caller owns audio preparation and account authority.
package transcription

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"unicode/utf8"

	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

type Core interface {
	dispatch.Core
	ModelOptions(context.Context, string) (protocol.ModelOptions, error)
	TranscriptionParameters(context.Context, string, protocol.TranscriptionParameterRequest) (protocol.TranscriptionResolution, error)
}

type Service struct {
	Store *dispatch.Store
	Core  Core
}

type Input struct {
	Project  string  `json:"project"`
	Segment  string  `json:"segment"`
	Start    int64   `json:"start_ms"`
	End      int64   `json:"end_ms"`
	ModelID  string  `json:"model_id"`
	Language *string `json:"language"`
	Target   *string `json:"target_language"`
	Revision *int64  `json:"expected_revision"`
}

type Result struct {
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

// Session lives only for one request. Credentials never enter a persisted input.
type Session struct {
	OwnerID    string
	Token      string       `json:"-"`
	Revalidate func() error `json:"-"`
}

type identity struct {
	ID          string
	Fingerprint string
	Resource    dispatch.Input
}

// Keep the legacy operation namespace and canonical JSON, including null
// language, target and revision, so pre-upgrade receipts remain addressable.
func identify(owner, op string, input Input, audio []byte) (identity, error) {
	if !attemptID.MatchString(op) || !segmentID.MatchString(input.Segment) ||
		input.Start < 0 || input.End <= input.Start || input.End-input.Start < 100 || input.End > 3600000 ||
		utf8.RuneCountInString(input.ModelID) < 1 || utf8.RuneCountInString(input.ModelID) > 36 ||
		(input.Language != nil && utf8.RuneCountInString(*input.Language) > 35) ||
		(input.Target != nil && utf8.RuneCountInString(*input.Target) > 35) {
		return identity{}, fault.New(422, "validation_error", "片段识别参数无效")
	}
	if len(audio) < 1 || int64(len(audio)) > protocol.MaxTranscriptionBytes {
		return identity{}, fault.New(413, "segment_audio_too_large", "片段音频必须为 1 字节至 10 MiB")
	}

	sum := sha256.Sum256(audio)
	digest := hex.EncodeToString(sum[:])
	raw, err := jsonio.PythonJSONCompact(struct {
		Input
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"byte_size"`
	}{input, digest, int64(len(audio))})
	if err != nil {
		return identity{}, err
	}
	fingerprint := sha256.Sum256(raw)
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("annotation-transcription\x00"+owner+"\x00"+op))
	return identity{
		ID: id.String(), Fingerprint: hex.EncodeToString(fingerprint[:]),
		Resource: dispatch.Input{
			SHA256: digest, Bytes: int64(len(audio)),
			Name: "segment-" + id.String() + ".wav", MIME: "audio/wav",
		},
	}, nil
}

func (s *Service) Execute(ctx context.Context, session Session, operation string, input Input, audio []byte) (Result, error) {
	if s == nil || s.Store == nil || s.Core == nil || session.Revalidate == nil {
		return Result{}, fault.New(503, "transcription_unavailable", "转录组件尚未连接")
	}
	key, err := identify(session.OwnerID, operation, input, audio)
	if err != nil {
		return Result{}, err
	}
	record, err := s.Store.Get(ctx, session.OwnerID, key.ID)
	envelope := record.Envelope
	if err != nil {
		var public *fault.Error
		if !errors.As(err, &public) || public.Status != 404 {
			return Result{}, err
		}
		envelope, err = s.resolve(ctx, session.Token, key.ID, input, key.Resource)
		if err != nil {
			return Result{}, err
		}
		if err := session.Revalidate(); err != nil {
			return Result{}, err
		}
	}
	// Only dispatch.Start can mint permission to issue a new request. Prior
	// uploads and submissions are reconciled using their original snapshot.
	runner := dispatch.Runner{Store: s.Store, Core: s.Core}
	record, err = runner.Start(ctx, session.Token, session.OwnerID, key.ID, key.Fingerprint, envelope, audio)
	if err != nil {
		return Result{}, err
	}
	if err := session.Revalidate(); err != nil {
		return Result{}, err
	}
	if record.Status == "completed" {
		var cached Result
		err := json.Unmarshal(record.Envelope.Value, &cached)
		return cached, err
	}
	task, err := runner.Wait(ctx, session.Token, record)
	if err != nil {
		return Result{}, err
	}
	if err := session.Revalidate(); err != nil {
		return Result{}, err
	}
	result, err := recognitionResult(input, record.Envelope.Request.Parameters, task)
	if err != nil {
		return Result{}, err
	}
	_, err = runner.Complete(ctx, session.OwnerID, key.ID, result)
	return result, err
}

func (s *Service) resolve(ctx context.Context, token, id string, input Input, resource dispatch.Input) (dispatch.Envelope, error) {
	options, err := s.Core.ModelOptions(ctx, token)
	if err != nil {
		return dispatch.Envelope{}, err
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
		return dispatch.Envelope{}, fault.New(409, "model_unavailable", "当前语音识别模型不可用")
	}
	parameters := map[string]any{"language": "auto"}
	if input.Language != nil {
		parameters["language"] = *input.Language
	}
	if input.Target != nil {
		parameters["target_language"] = *input.Target
	}
	resolved, err := s.Core.TranscriptionParameters(ctx, token, protocol.TranscriptionParameterRequest{ModelID: input.ModelID, ByteSize: resource.Bytes, Parameters: parameters})
	if err != nil {
		return dispatch.Envelope{}, err
	}

	return dispatch.Envelope{Input: resource, Request: protocol.Execution{
		ApplicationID: s.Core.ApplicationID(), RequestID: id, SessionID: "annotation-transcription",
		Kind: "model", Capability: "speech_recognition", ConnectionID: model.ConnectionID, Model: model.Model, Parameters: resolved.Parameters,
	}}, nil
}

func recognitionResult(input Input, parameters map[string]any, task protocol.Task) (Result, error) {
	text := textutil.Trim(task.Text)
	if text == "" && len(task.Result) > 0 {
		var v struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(task.Result, &v); err != nil {
			return Result{}, err
		}
		text = textutil.Trim(v.Text)
	}
	if utf8.RuneCountInString(text) > 20000 {
		return Result{}, fault.New(502, "transcription_text_too_long", "识别文本超过单个标注片段允许的长度")
	}
	language, _ := parameters["language"].(string)
	if language == "" {
		language = "auto"
	}
	var target *string
	if v, ok := parameters["target_language"].(string); ok && v != "" {
		target = &v
	}

	return Result{Text: text, ModelID: input.ModelID, LogID: task.ID,
		RequestedLanguage: input.Language, ResolvedLanguage: language,
		RequestedTarget: input.Target, ResolvedTarget: target}, nil
}
