package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"unicode/utf8"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

var operationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidProjectOperation preserves the annotation provider's narrower identifier
// alphabet before an import uploads an original or reserves a receipt.
func ValidProjectOperation(id string) bool { return operationID.MatchString(id) }

func operationFingerprint(value any) (string, error) {
	raw, err := jsonio.PythonJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func readCreation(ctx context.Context, q operations.Query, scope operations.Scope) (Project, bool, error) {
	raw, found, err := operations.Lookup(ctx, q, scope)
	if err != nil || !found {
		return Project{}, found, err
	}
	var saved Project
	if json.Unmarshal(raw, &saved) != nil || saved.ID != scope.Resource {
		return Project{}, false, fault.New(503, "invalid_creation_receipt", "录音标注创建回执不匹配")
	}
	// Older deletion paths left the full creation response behind.
	var exists int
	err = q.QueryRowContext(ctx, "SELECT 1 FROM audio_annotation_projects WHERE owner_user_id=? AND id=?", scope.Owner, saved.ID).Scan(&exists)
	if err == sql.ErrNoRows {
		return Project{}, false, fault.New(410, "operation_result_erased", "此录音标注任务已删除")
	}
	if err != nil {
		return Project{}, false, err
	}
	return saved, true, nil
}

func (s *Store) CreateProject(ctx context.Context, owner, operation, title string, audio SourceAudio, length int64, content document.Content, refresh func(context.Context) error) (Project, error) {
	var result Project
	if s.References == nil {
		return result, fault.New(503, "retention_unavailable", "素材引用协调器未连接")
	}
	if !ValidProjectOperation(operation) || owner == "" || utf8.RuneCountInString(title) > 120 || textutil.Trim(title) == "" || audio.ID == "" || audio.ByteSize <= 0 {
		return result, fault.New(422, "validation_error", "任务名称、来源音频或操作编号无效")
	}
	title = textutil.Trim(title)
	content, err := content.Detached()
	if err != nil {
		return result, err
	}
	if err := content.Normalize(length); err != nil {
		return result, err
	}
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(owner+"\x00annotation-create\x00"+operation)).String()
	fingerprint, err := operationFingerprint(map[string]any{"title": title, "asset_id": audio.ID, "duration_ms": length, "content": content})
	if err != nil {
		return result, err
	}
	scope := operations.Scope{Owner: owner, Kind: "annotation-create", Resource: id, Request: operation, Fingerprint: fingerprint}
	unlock, err := s.projectWrites.Lock(ctx, scope.Owner, scope.Resource)
	if err != nil {
		return result, err
	}
	defer unlock()
	read := operations.AuthorizedReplay(ctx, scope, refresh, readCreation)
	if saved, found, err := read(s.db); err != nil || found {
		return saved, err
	}
	if err := refresh(ctx); err != nil {
		return result, err
	}
	if err := operations.Reserve(ctx, s.db, scope); err != nil {
		return result, err
	}
	p, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: "annotation-create-" + operation, Kind: "project", ResourceID: id, Expected: -1, Assets: []string{audio.ID}})
	if err != nil {
		if saved, found, replayErr := read(s.db); found || replayErr != nil {
			return saved, replayErr
		}
		s.References.AbortOnError(err, p)
		return Project{}, err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if saved, found, err := read(tx); err != nil || found {
			result = saved
			return err
		}
		if err := refresh(ctx); err != nil {
			return err
		}
		now := s.clock()
		updated, err := timestamp(now)
		if err != nil {
			return err
		}
		speakers, err := json.Marshal(content.Speakers)
		if err != nil {
			return err
		}
		emotions, err := json.Marshal(content.Emotions)
		if err != nil {
			return err
		}
		segments, err := json.Marshal(content.Segments)
		if err != nil {
			return err
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?)", id, owner, audio.ID, title, length, now, now)); err != nil {
			return err
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO audio_annotation_documents(project_id,schema_version,speakers,custom_emotions,segments,revision,updated_at) VALUES(?,?,?,?,?,0,?)", id, content.Schema, string(speakers), string(emotions), string(segments), now)); err != nil {
			return err
		}
		if err := operations.RequireProjectInsert(tx.ExecContext(ctx, "INSERT INTO audio_annotation_waveforms(project_id,duration_ms,peaks,revision,updated_at) VALUES(?,?,'[]',0,?)", id, length, now)); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, 0, false); err != nil {
			return err
		}
		card, err := preview(Waveform{Waveform: document.Waveform{Duration: length, Peaks: [][]float64{}}}, document.Snapshot{Content: content}, length)
		if err != nil {
			return err
		}
		reviewed := 0
		for _, segment := range content.Segments {
			if segment.Status == "reviewed" {
				reviewed++
			}
		}
		result = Project{ID: id, Title: title, AssetID: audio.ID, AssetDisplayName: audio.DisplayName, OriginalFilename: audio.OriginalFilename, MIMEType: audio.MIMEType, ByteSize: audio.ByteSize, Duration: length, SegmentCount: len(content.Segments), ReviewedCount: reviewed, CreatedAt: updated, UpdatedAt: updated, Preview: card}
		if err := operations.Record(ctx, tx, scope, result); err != nil {
			return err
		}
		return refresh(ctx)
	})
	if err != nil {
		s.References.AbortOnError(err, p)
		return Project{}, err
	}
	if err := s.References.Deliver(ctx, owner, p.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "任务已保存，素材引用回执仍待核对；请查询原操作，勿重复创建")
	}
	return result, nil
}
func (s *Store) DeleteProject(ctx context.Context, owner, id string, expected int64, operation string, lookup LookupAudio, refresh func(context.Context) error) error {
	if s.References == nil {
		return fault.New(503, "retention_unavailable", "素材引用协调器未连接")
	}
	if expected < 0 || !ValidProjectOperation(operation) {
		return fault.New(422, "validation_error", "删除版本或操作编号无效")
	}
	fingerprint, err := operationFingerprint(map[string]any{"project_id": id, "expected_revision": expected})
	if err != nil {
		return err
	}
	scope := operations.Scope{Owner: owner, Kind: "annotation-delete", Resource: id, Request: operation, Fingerprint: fingerprint}
	unlock, err := s.projectWrites.Lock(ctx, scope.Owner, scope.Resource)
	if err != nil {
		return err
	}
	defer unlock()
	read := operations.AuthorizedReplay(ctx, scope, refresh, operations.Lookup)
	if _, exists, err := read(s.db); err != nil || exists {
		return err
	}
	if err := refresh(ctx); err != nil {
		return err
	}
	if err := operations.Reserve(ctx, s.db, scope); err != nil {
		return err
	}
	current, err := s.Project(ctx, owner, id, lookup)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		if err := refresh(ctx); err != nil {
			return err
		}
		return conflict(expected, current.Revision, current)
	}
	p, err := s.References.PrepareAttempt(ctx, owner, assets.ReferenceChange{RequestID: "annotation-delete-" + operation, Kind: "project", ResourceID: id, Expected: expected, Assets: []string{}})
	if err != nil {
		if _, exists, replayErr := read(s.db); exists || replayErr != nil {
			return replayErr
		}
		s.References.AbortOnError(err, p)
		return err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if _, exists, err := read(tx); err != nil || exists {
			return err
		}
		if err := refresh(ctx); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, "DELETE FROM audio_annotation_projects WHERE owner_user_id=? AND id=? AND revision=?", owner, id, expected)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return err
		}
		if n != 1 {
			return fault.New(409, "revision_conflict", "任务已更新，请刷新后重新删除")
		}
		if err := operations.EraseResource(ctx, tx, owner, "annotation-create", id, ""); err != nil {
			return err
		}
		if err := operations.EraseResource(ctx, tx, owner, "annotation", id, ""); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, expected+1, true); err != nil {
			return err
		}
		if err := operations.Record(ctx, tx, scope, map[string]bool{"deleted": true}); err != nil {
			return err
		}
		return refresh(ctx)
	})
	if err != nil {
		s.References.AbortOnError(err, p)
		return err
	}
	if err := s.References.Deliver(ctx, owner, p.RequestID); err != nil {
		return fault.New(503, "retention_unconfirmed", "任务删除已记录，素材引用回执仍待核对")
	}
	return nil
}
