package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
	"github.com/google/uuid"
)

var operationID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func operationFingerprint(value any) (string, error) {
	raw, err := jsonio.PythonJSON(value)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func receipt(ctx context.Context, q query, owner, kind, id, request, fingerprint string) (json.RawMessage, bool, error) {
	return operations.Lookup(ctx, q, operations.Scope{Owner: owner, Kind: kind, Resource: id, Request: request, Fingerprint: fingerprint})
}
func (s *Store) reserveOperation(ctx context.Context, owner, kind, id, request, fingerprint string) error {
	return operations.Reserve(ctx, s.db, operations.Scope{Owner: owner, Kind: kind, Resource: id, Request: request, Fingerprint: fingerprint})
}
func recordOperation(ctx context.Context, tx *sql.Tx, owner, kind, id, request, fingerprint string, result any, _ string) error {
	return operations.Record(ctx, tx, operations.Scope{Owner: owner, Kind: kind, Resource: id, Request: request, Fingerprint: fingerprint}, result)
}
func (s *Store) recoverRollback(p retention.Prepared, err error) {
	var unknown *sqlite.CommitError
	if errors.As(err, &unknown) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if s.References.AbortAfterRollback(ctx, p) == nil {
		_ = s.References.Deliver(ctx, p.Owner, p.RequestID)
	}
}

func (s *Store) CreateProject(ctx context.Context, owner, operation, title string, audio SourceAudio, length int64, content document.Content) (Project, error) {
	var result Project
	if s.References == nil {
		return result, fault.New(503, "retention_unavailable", "素材引用协调器未连接")
	}
	if !operationID.MatchString(operation) || owner == "" || utf8.RuneCountInString(title) > 120 || textutil.Trim(title) == "" || audio.ID == "" || audio.ByteSize <= 0 {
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
	read := func(q query) (bool, error) {
		raw, exists, err := receipt(ctx, q, owner, "annotation-create", id, operation, fingerprint)
		if err != nil || !exists {
			return exists, err
		}
		err = json.Unmarshal(raw, &result)
		return true, err
	}
	if exists, err := read(s.db); err != nil || exists {
		return result, err
	}
	if err := s.reserveOperation(ctx, owner, "annotation-create", id, operation, fingerprint); err != nil {
		return result, err
	}
	p, err := s.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: "annotation-create-" + operation, Kind: "project", ResourceID: id, Expected: -1, Assets: []string{audio.ID}})
	if err != nil {
		if exists, replayErr := read(s.db); exists || replayErr != nil {
			return result, replayErr
		}
		s.recoverRollback(p, err)
		return result, err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if exists, err := read(tx); err != nil || exists {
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
		if _, err := tx.ExecContext(ctx, "INSERT INTO audio_annotation_projects(id,owner_user_id,asset_id,title,duration_ms,revision,created_at,updated_at) VALUES(?,?,?,?,?,0,?,?)", id, owner, audio.ID, title, length, now, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO audio_annotation_documents(project_id,schema_version,speakers,custom_emotions,segments,revision,updated_at) VALUES(?,?,?,?,?,0,?)", id, content.Schema, string(speakers), string(emotions), string(segments), now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO audio_annotation_waveforms(project_id,duration_ms,peaks,revision,updated_at) VALUES(?,?,'[]',0,?)", id, length, now); err != nil {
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
		return recordOperation(ctx, tx, owner, "annotation-create", id, operation, fingerprint, result, now)
	})
	if err != nil {
		s.recoverRollback(p, err)
		return result, err
	}
	if err := s.References.Deliver(ctx, owner, p.RequestID); err != nil {
		return result, fault.New(503, "retention_unconfirmed", "任务已保存，素材引用回执仍待核对；请查询原操作，勿重复创建")
	}
	return result, nil
}
func (s *Store) DeleteProject(ctx context.Context, owner, id string, expected int64, operation string, lookup LookupAudio) error {
	if s.References == nil {
		return fault.New(503, "retention_unavailable", "素材引用协调器未连接")
	}
	if expected < 0 || !operationID.MatchString(operation) {
		return fault.New(422, "validation_error", "删除版本或操作编号无效")
	}
	fingerprint, err := operationFingerprint(map[string]any{"project_id": id, "expected_revision": expected})
	if err != nil {
		return err
	}
	read := func(q query) (bool, error) {
		_, exists, err := receipt(ctx, q, owner, "annotation-delete", id, operation, fingerprint)
		return exists, err
	}
	if exists, err := read(s.db); err != nil || exists {
		return err
	}
	if err := s.reserveOperation(ctx, owner, "annotation-delete", id, operation, fingerprint); err != nil {
		return err
	}
	current, err := s.Project(ctx, owner, id, lookup)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return conflict(expected, current.Revision, current)
	}
	p, err := s.References.Prepare(ctx, owner, assets.ReferenceChange{RequestID: "annotation-delete-" + operation, Kind: "project", ResourceID: id, Expected: expected, Assets: []string{}})
	if err != nil {
		if exists, replayErr := read(s.db); exists || replayErr != nil {
			return replayErr
		}
		s.recoverRollback(p, err)
		return err
	}
	err = sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if exists, err := read(tx); err != nil || exists {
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
		if _, err := tx.ExecContext(ctx, "DELETE FROM project_operation_receipts WHERE owner_user_id=? AND resource_kind='annotation' AND resource_id=?", owner, id); err != nil {
			return err
		}
		if err := s.References.Record(ctx, tx, p, expected+1, true); err != nil {
			return err
		}
		return recordOperation(ctx, tx, owner, "annotation-delete", id, operation, fingerprint, map[string]bool{"deleted": true}, s.clock())
	})
	if err != nil {
		s.recoverRollback(p, err)
		return err
	}
	if err := s.References.Deliver(ctx, owner, p.RequestID); err != nil {
		return fault.New(503, "retention_unconfirmed", "任务删除已记录，素材引用回执仍待核对")
	}
	return nil
}
