// Package storage owns annotation persistence; every query is explicitly owner-bound.
package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/operations"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
)

type Store struct {
	db            *sql.DB
	now           func() time.Time
	References    *retention.Source
	projectWrites operations.ProjectWrites
}

func New(db *sql.DB) *Store {
	return &Store{db: db, now: time.Now}
}

type query interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func timestamp(value string) (string, error) {
	for _, layout := range []string{"2006-01-02 15:04:05.999999999", time.RFC3339Nano, "2006-01-02T15:04:05.999999999"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return iso(parsed), nil
		}
	}
	return "", fmt.Errorf("历史时间记录不可读")
}
func iso(value time.Time) string {
	value = value.UTC().Truncate(time.Microsecond)
	if value.Nanosecond() == 0 {
		return value.Format("2006-01-02T15:04:05Z")
	}
	return value.Format("2006-01-02T15:04:05.000000Z")
}
func (s *Store) clock() string {
	return s.now().UTC().Truncate(time.Microsecond).Format("2006-01-02 15:04:05.000000")
}
func duration(ctx context.Context, q query, owner, id string) (int64, error) {
	var value int64
	err := q.QueryRowContext(ctx, "SELECT duration_ms FROM audio_annotation_projects WHERE owner_user_id=? AND id=?", owner, id).Scan(&value)
	if err == sql.ErrNoRows {
		return 0, fault.New(404, "not_found", "标注任务不存在")
	}
	return value, err
}
func readDocument(ctx context.Context, q query, owner, id string) (document.Snapshot, int64, error) {
	duration, err := duration(ctx, q, owner, id)
	if err != nil {
		return document.Snapshot{}, 0, err
	}
	var result document.Snapshot
	var speakers, emotions, segments, updated string
	err = q.QueryRowContext(ctx, "SELECT d.project_id,d.schema_version,d.speakers,d.custom_emotions,d.segments,d.revision,CAST(d.updated_at AS TEXT) FROM audio_annotation_documents d JOIN audio_annotation_projects p ON p.id=d.project_id WHERE p.owner_user_id=? AND p.id=?", owner, id).Scan(&result.ProjectID, &result.Schema, &speakers, &emotions, &segments, &result.Revision, &updated)
	if err == sql.ErrNoRows {
		return result, 0, fault.New(500, "project_corrupt", "标注文档不存在")
	}
	if err != nil {
		return result, 0, err
	}
	if err = json.Unmarshal([]byte(speakers), &result.Speakers); err != nil {
		return result, 0, err
	}
	if err = json.Unmarshal([]byte(emotions), &result.Emotions); err != nil {
		return result, 0, err
	}
	if err = json.Unmarshal([]byte(segments), &result.Segments); err != nil {
		return result, 0, err
	}
	if err = result.Normalize(duration); err != nil {
		return result, 0, fault.New(500, "project_corrupt", "已有标注文档未通过校验；没有覆盖原记录")
	}
	result.UpdatedAt, err = timestamp(updated)
	return result, duration, err
}
func conflict(expected, current int64, snapshot any) error {
	return fault.Revision(expected, current, snapshot)
}
func (s *Store) Document(ctx context.Context, owner, id string) (document.Snapshot, error) {
	v, _, err := readDocument(ctx, s.db, owner, id)
	return v, err
}

// Recheck after taking the SQLite write connection and before committing or
// exposing any snapshot (including a replay or the current side of a conflict).
func (s *Store) editTransaction(ctx context.Context, refresh func(context.Context) error, edit func(*sql.Tx) error) error {
	if refresh == nil {
		return fault.New(503, "core_identity_unavailable", "标注写入缺少当前账号授权")
	}
	return sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := refresh(ctx); err != nil {
			return err
		}
		err := edit(tx)
		if denied := refresh(ctx); denied != nil {
			return denied
		}
		return err
	})
}

// These companion writes are not revision checks. A missing row must roll
// back the content mutation and must not be reported as a stale document.
func requireEditRow(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fault.New(503, "annotation_write_unconfirmed", "标注内容未能完整保存")
	}
	return nil
}
func writeDocument(ctx context.Context, tx *sql.Tx, owner, id string, expected int64, content document.Content, now string) (document.Snapshot, error) {
	speakers, err := json.Marshal(content.Speakers)
	if err != nil {
		return document.Snapshot{}, err
	}
	emotions, err := json.Marshal(content.Emotions)
	if err != nil {
		return document.Snapshot{}, err
	}
	segments, err := json.Marshal(content.Segments)
	if err != nil {
		return document.Snapshot{}, err
	}
	result, err := tx.ExecContext(ctx, "UPDATE audio_annotation_documents SET schema_version=?,speakers=?,custom_emotions=?,segments=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=? AND EXISTS(SELECT 1 FROM audio_annotation_projects WHERE id=? AND owner_user_id=?)", content.Schema, string(speakers), string(emotions), string(segments), now, id, expected, id, owner)
	if err != nil {
		return document.Snapshot{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return document.Snapshot{}, err
	}
	if n != 1 {
		current, _, err := readDocument(ctx, tx, owner, id)
		if err != nil {
			return current, err
		}
		return current, conflict(expected, current.Revision, current)
	}
	if err := requireEditRow(tx.ExecContext(ctx, "UPDATE audio_annotation_projects SET updated_at=? WHERE id=? AND owner_user_id=?", now, id, owner)); err != nil {
		return document.Snapshot{}, err
	}
	v, _, err := readDocument(ctx, tx, owner, id)
	return v, err
}
func (s *Store) PutDocument(ctx context.Context, owner, id string, body document.Put, refresh func(context.Context) error) (document.Snapshot, error) {
	var result document.Snapshot
	if body.Expected == nil || *body.Expected < 0 {
		return result, fault.New(422, "validation", "需要文档修订版本")
	}
	err := s.editTransaction(ctx, refresh, func(tx *sql.Tx) error {
		length, err := duration(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if err := body.Content.Normalize(length); err != nil {
			return err
		}
		result, err = writeDocument(ctx, tx, owner, id, *body.Expected, body.Content, s.clock())
		return err
	})
	if err != nil {
		return document.Snapshot{}, err
	}
	return result, nil
}
func (s *Store) EditDocument(ctx context.Context, owner, id string, body document.Batch, refresh func(context.Context) error) (document.Snapshot, error) {
	var result document.Snapshot
	if body.Expected == nil || *body.Expected < 0 || body.RequestID == "" || len(body.RequestID) > 64 {
		return result, fault.New(422, "validation", "需要文档版本和操作请求编号")
	}
	canonical, err := jsonio.PythonJSON(body)
	if err != nil {
		return result, err
	}
	sum := sha256.Sum256(canonical)
	fingerprint := hex.EncodeToString(sum[:])
	err = s.editTransaction(ctx, refresh, func(tx *sql.Tx) error {
		if _, err := duration(ctx, tx, owner, id); err != nil {
			return err
		}
		scope := operations.Scope{Owner: owner, Kind: "annotation", Resource: id, Request: body.RequestID, Fingerprint: fingerprint}
		raw, found, err := operations.Lookup(ctx, tx, scope)
		if err != nil {
			return err
		}
		if found {
			if json.Unmarshal(raw, &result) != nil || result.ProjectID != id || result.Revision != *body.Expected+1 {
				return fault.New(503, "invalid_edit_receipt", "标注操作回执不匹配")
			}
			return nil
		}
		current, length, err := readDocument(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if current.Revision != *body.Expected {
			return conflict(*body.Expected, current.Revision, current)
		}
		candidate, err := document.Transform(current.Content, body, length)
		if err != nil {
			return err
		}
		now := s.clock()
		result, err = writeDocument(ctx, tx, owner, id, *body.Expected, candidate, now)
		if err != nil {
			return err
		}
		encoded, err := json.Marshal(result)
		if err != nil {
			return err
		}
		// Keep the existing durable JSON representation for annotation edits.
		return requireEditRow(tx.ExecContext(ctx, "INSERT INTO project_operation_receipts(owner_user_id,resource_kind,resource_id,request_id,fingerprint,result,created_at) VALUES(?,'annotation',?,?,?,?,?)", owner, id, body.RequestID, fingerprint, string(encoded), now))
	})
	if err != nil {
		return document.Snapshot{}, err
	}
	return result, nil
}

type Waveform struct {
	document.Waveform
	ProjectID string `json:"project_id"`
	Revision  int64  `json:"revision"`
	UpdatedAt string `json:"updated_at"`
}

func readWaveform(ctx context.Context, q query, owner, id string) (Waveform, int64, error) {
	length, err := duration(ctx, q, owner, id)
	if err != nil {
		return Waveform{}, 0, err
	}
	var result Waveform
	var peaks, updated string
	err = q.QueryRowContext(ctx, "SELECT w.project_id,w.duration_ms,w.peaks,w.revision,CAST(w.updated_at AS TEXT) FROM audio_annotation_waveforms w JOIN audio_annotation_projects p ON p.id=w.project_id WHERE p.owner_user_id=? AND p.id=?", owner, id).Scan(&result.ProjectID, &result.Duration, &peaks, &result.Revision, &updated)
	if err == sql.ErrNoRows {
		return result, 0, fault.New(500, "project_corrupt", "波形数据不存在")
	}
	if err != nil {
		return result, 0, err
	}
	if err := json.Unmarshal([]byte(peaks), &result.Peaks); err != nil {
		return result, 0, err
	}
	if result.Peaks == nil {
		result.Peaks = [][]float64{}
	}
	result.UpdatedAt, err = timestamp(updated)
	return result, length, err
}
func (s *Store) Waveform(ctx context.Context, owner, id string) (Waveform, error) {
	v, _, err := readWaveform(ctx, s.db, owner, id)
	return v, err
}
func (s *Store) PutWaveform(ctx context.Context, owner, id string, expected int64, body document.Waveform, refresh func(context.Context) error) (Waveform, error) {
	var result Waveform
	if expected < 0 {
		return result, fault.New(422, "validation", "波形修订版本无效")
	}
	if err := body.Validate(); err != nil {
		return result, err
	}
	err := s.editTransaction(ctx, refresh, func(tx *sql.Tx) error {
		length, err := duration(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if body.Duration < length-100 || body.Duration > length+100 {
			return fault.New(422, "waveform_duration_mismatch", "波形时长与音频不一致")
		}
		peaks, err := json.Marshal(body.Peaks)
		if err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, "UPDATE audio_annotation_waveforms SET duration_ms=?,peaks=?,revision=revision+1,updated_at=? WHERE project_id=? AND revision=? AND EXISTS(SELECT 1 FROM audio_annotation_projects WHERE id=? AND owner_user_id=?)", length, string(peaks), s.clock(), id, expected, id, owner)
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		if err != nil {
			return err
		}
		current, _, err := readWaveform(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		if n != 1 {
			return conflict(expected, current.Revision, current)
		}
		result = current
		return nil
	})
	if err != nil {
		return Waveform{}, err
	}
	return result, nil
}
