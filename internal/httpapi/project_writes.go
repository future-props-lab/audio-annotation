package httpapi

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/projecthttp"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

func projectOperation(w http.ResponseWriter, r *http.Request) (string, error) {
	op, err := operations.ProjectRequestIDOrNew(r.Header)
	if err != nil {
		return "", err
	}
	if !storage.ValidProjectOperation(op) {
		return "", fault.New(422, "validation_error", "操作编号无效")
	}
	w.Header().Set("X-FPL-Operation-ID", op)
	return op, nil
}
func (a Annotation) create(r *http.Request, p apphost.Principal, title, assetID string, content document.Content, operation string) (storage.Project, error) {
	return a.createUsing(r, p, title, assetID, func(int64) (document.Content, error) { return content, nil }, operation)
}
func (a Annotation) createUsing(r *http.Request, p apphost.Principal, title, assetID string, build func(int64) (document.Content, error), operation string) (storage.Project, error) {
	if utf8.RuneCountInString(title) > 120 || textutil.Trim(title) == "" || utf8.RuneCountInString(assetID) < 1 || utf8.RuneCountInString(assetID) > 36 {
		return storage.Project{}, fault.New(422, "validation_error", "任务名称或音频无效")
	}
	if a.Files == nil {
		return storage.Project{}, fault.New(503, "media_unavailable", "素材库尚未连接")
	}
	file, asset, err := a.Files.Content(r.Context(), p.OwnerID, assetID)
	if err != nil {
		return storage.Project{}, err
	}
	defer file.Close()
	if asset.Kind != "audio" || !strings.HasPrefix(asset.MIMEType, "audio/") {
		return storage.Project{}, fault.New(422, "invalid_audio", "标注任务只能使用音频文件")
	}
	if asset.ByteSize > 100<<20 {
		return storage.Project{}, fault.New(413, "audio_too_large", "音频不能超过 100 MiB")
	}
	length, err := a.Tools.Duration(r.Context(), file)
	if err != nil {
		return storage.Project{}, err
	}
	content, err := build(length)
	if err != nil {
		return storage.Project{}, err
	}
	if err := p.Refresh(r.Context()); err != nil {
		return storage.Project{}, err
	}
	return a.Store.CreateProject(r.Context(), p.OwnerID, operation, title, storage.SourceAudio{ID: asset.ID, DisplayName: asset.DisplayName, OriginalFilename: asset.OriginalFilename, MIMEType: asset.MIMEType, ByteSize: asset.ByteSize}, length, content, p.Refresh)
}
func (a Annotation) installWrites(mux *http.ServeMux) {
	const base = "/v1/audio-annotation"
	mux.HandleFunc("POST "+base+"/projects", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			Title   string `json:"title"`
			AssetID string `json:"asset_id"`
		}](w, r, 16384)
		if err != nil {
			return err
		}
		op, err := projectOperation(w, r)
		if err != nil {
			return err
		}

		result, err := a.createUsing(r, p, body.Title, body.AssetID, func(length int64) (document.Content, error) {
			return document.Content{Segments: []document.Segment{{ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte("annotation-initial-segment\x00"+p.OwnerID+"\x00"+op)).String(), Start: 0, End: length, Status: "draft"}}}, nil
		}, op)
		return projecthttp.WriteEdit(w, r, p, result, err)
	}))
	mux.HandleFunc("POST "+base+"/imports", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		body, err := jsonio.Decode[struct {
			document.Content
			Title   string `json:"title"`
			AssetID string `json:"asset_id"`
		}](w, r, 16<<20)
		if err != nil {
			return err
		}
		op, err := projectOperation(w, r)
		if err != nil {
			return err
		}
		result, err := a.create(r, p, body.Title, body.AssetID, body.Content, op)
		return projecthttp.WriteEdit(w, r, p, result, err)
	}))
	mux.HandleFunc("DELETE "+base+"/projects/{project}", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, true)
		if err != nil {
			return err
		}
		revision, err := expected(r)
		if err != nil {
			return err
		}
		op, err := projectOperation(w, r)
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		err = a.Store.DeleteProject(r.Context(), p.OwnerID, r.PathValue("project"), revision, op, a.Audio, p.Refresh)
		return projecthttp.WriteDeletion(w, r, p, err)
	}))
	mux.HandleFunc("GET "+base+"/projects/{project}/segments/{segment}/audio", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		revision, err := expected(r)
		if err != nil {
			return err
		}
		project, selected, err := a.projectSegment(r.Context(), p.OwnerID, r.PathValue("project"), r.PathValue("segment"), revision)
		if err != nil {
			return projecthttp.WriteRead(w, r, p, nil, err)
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
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Header().Set("Content-Disposition", `attachment; filename="segment.wav"`)
		http.ServeContent(w, r, "segment.wav", timeZero, clip)
		return nil
	}))
}

// Download and saved transcription must select the same revision before cropping.
func (a Annotation) projectSegment(ctx context.Context, owner, projectID, segmentID string, revision int64) (storage.Project, document.Segment, error) {
	project, err := a.Store.Project(ctx, owner, projectID, a.Audio)
	if err != nil {
		return storage.Project{}, document.Segment{}, err
	}
	snapshot, err := a.Store.Document(ctx, owner, project.ID)
	if err != nil {
		return storage.Project{}, document.Segment{}, err
	}
	if snapshot.Revision != revision {
		return storage.Project{}, document.Segment{}, fault.Revision(revision, snapshot.Revision, snapshot)
	}
	for i := range snapshot.Segments {
		if snapshot.Segments[i].ID == segmentID {
			return project, snapshot.Segments[i], nil
		}
	}
	return storage.Project{}, document.Segment{}, fault.New(404, "not_found", "片段不存在")
}
