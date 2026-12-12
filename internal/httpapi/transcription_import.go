package httpapi

import (
	"context"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/protocol"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/google/uuid"
)

type TranscriptionSource interface {
	TranscriptionSource(context.Context, string, string) (protocol.TranscriptionSource, error)
	ResourceBytes(context.Context, string, protocol.Resource, int64) ([]byte, error)
}

func (a Annotation) installTranscriptionImport(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/audio-annotation/transcription-imports", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			Source   string                       `json:"source_kind"`
			TaskID   string                       `json:"task_id"`
			Title    string                       `json:"title"`
			AssetID  string                       `json:"asset_id"`
			Text     string                       `json:"text"`
			Segments []document.TranscriptSegment `json:"segments"`
		}](w, r, 16<<20)
		if err != nil {
			return err
		}
		op, err := projectOperation(w, r)
		if err != nil {
			return err
		}

		if body.Source == "task" {
			if a.TranscriptionImports == nil || a.Files == nil {
				return fault.New(503, "transcription_source_unavailable", "Core 转录来源尚未连接")
			}
			source, err := a.TranscriptionImports.TranscriptionSource(r.Context(), p.Token, body.TaskID)
			if err != nil {
				return err
			}
			original, err := a.TranscriptionImports.ResourceBytes(r.Context(), p.Token, source.Resource, 100<<20)
			if err != nil {
				return err
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			asset, err := a.Files.UploadLibrary(r.Context(), p.OwnerID, assets.Upload{RequestID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("annotation-task-original\x00"+op+"\x00"+source.TaskID)).String(), Filename: source.Resource.Name, MIME: source.Resource.MIMEType, Data: original, MaxBytes: 100 << 20})
			if err != nil {
				return err
			}
			body.AssetID = asset.ID
			body.Text = source.Text
			body.Segments = make([]document.TranscriptSegment, 0, len(source.Segments))
			for _, v := range source.Segments {
				body.Segments = append(body.Segments, document.TranscriptSegment{Speaker: v.Speaker, Start: v.Start, End: v.End, Text: v.Text})
			}
			if body.Title == "" {
				body.Title = strings.TrimSuffix(source.Resource.Name, filepath.Ext(source.Resource.Name))
				if body.Title == "" {
					body.Title = "录音标注"
				}
				runes := []rune(body.Title)
				body.Title = string(runes[:min(len(runes), 120)])
			}
		} else if body.Source != "json" || body.TaskID != "" {
			return fault.New(422, "validation_error", "需要 JSON 转录来源")
		}
		counter := 0
		build := func(duration int64) (document.Content, error) {
			return document.Transcription(body.Text, body.Segments, duration, func() string {
				counter++
				return uuid.NewSHA1(uuid.NameSpaceURL, []byte("annotation-transcript\x00"+p.OwnerID+"\x00"+op+"\x00"+strconv.Itoa(counter))).String()
			})
		}
		result, err := a.createUsing(r, p, body.Title, body.AssetID, build, op)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, result)
		return nil
	}))
}
