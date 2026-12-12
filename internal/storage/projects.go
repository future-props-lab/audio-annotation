package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/future-props-lab/audio-annotation/internal/document"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/sqlite"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/textutil"
)

type SourceAudio struct {
	ID, DisplayName, OriginalFilename, MIMEType string
	ByteSize                                    int64
}
type LookupAudio func(context.Context, string, string) (SourceAudio, error)
type Preview struct {
	Kind           string    `json:"kind"`
	SourceRevision *int64    `json:"source_revision"`
	SourceID       *string   `json:"source_id"`
	SourceTime     int64     `json:"source_time"`
	Version        string    `json:"version"`
	URLs           []string  `json:"urls"`
	Label          string    `json:"label"`
	Text           string    `json:"text"`
	Peaks          []float64 `json:"peaks"`
	Cells          [][]any   `json:"cells"`
}
type Project struct {
	ID               string  `json:"id"`
	Title            string  `json:"title"`
	AssetID          string  `json:"asset_id"`
	AssetDisplayName string  `json:"asset_display_name"`
	OriginalFilename string  `json:"original_filename"`
	MIMEType         string  `json:"mime_type"`
	ByteSize         int64   `json:"byte_size"`
	Duration         int64   `json:"duration_ms"`
	SegmentCount     int     `json:"segment_count"`
	ReviewedCount    int     `json:"reviewed_segment_count"`
	WaveformReady    bool    `json:"waveform_ready"`
	DocumentRevision int64   `json:"document_revision"`
	Revision         int64   `json:"revision"`
	CreatedAt        string  `json:"created_at"`
	UpdatedAt        string  `json:"updated_at"`
	Preview          Preview `json:"preview"`
}

func preview(w Waveform, d document.Snapshot, length int64) (Preview, error) {
	peaks := []float64{}
	count := 0
	for _, channel := range w.Peaks {
		count = max(count, len(channel))
	}
	if count > 0 {
		bins := min(96, count)
		for index := range bins {
			start, end := index*count/bins, (index+1)*count/bins
			peak := float64(0)
			for _, channel := range w.Peaks {
				for i := start; i < min(end, len(channel)); i++ {
					peak = max(peak, math.Abs(channel[i]))
				}
			}
			peaks = append(peaks, peak)
		}
	}
	text := ""
	for _, s := range d.Segments {
		if s.Text != "" {
			runes := []rune(s.Text)
			text = string(runes[:min(400, len(runes))])
			break
		}
	}
	numbers := []json.Number{}
	for _, v := range peaks {
		value := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(value, ".eE") {
			value += ".0"
		}
		numbers = append(numbers, json.Number(value))
	}
	canonical, err := jsonio.PythonJSONASCII([]any{w.Revision, d.Revision, numbers, text})
	if err != nil {
		return Preview{}, err
	}
	sum := sha256.Sum256(canonical)
	seconds := length / 1000
	return Preview{Kind: "waveform", Version: hex.EncodeToString(sum[:])[:24], URLs: []string{}, Label: fmt.Sprintf("%d:%02d", seconds/60, seconds%60), Text: text, Peaks: peaks, Cells: [][]any{}}, nil
}
func (s *Store) Project(ctx context.Context, owner, id string, lookup LookupAudio) (Project, error) {
	var p Project
	var created, updated string
	err := s.db.QueryRowContext(ctx, "SELECT id,title,asset_id,duration_ms,revision,CAST(created_at AS TEXT),CAST(updated_at AS TEXT) FROM audio_annotation_projects WHERE owner_user_id=? AND id=?", owner, id).Scan(&p.ID, &p.Title, &p.AssetID, &p.Duration, &p.Revision, &created, &updated)
	if err == sql.ErrNoRows {
		return p, fault.New(404, "not_found", "标注任务不存在")
	}
	if err != nil {
		return p, err
	}
	if lookup == nil {
		return p, fmt.Errorf("资源服务未连接")
	}
	a, err := lookup(ctx, owner, p.AssetID)
	if err != nil {
		return p, err
	}
	if a.ID != p.AssetID {
		return p, fault.New(500, "project_corrupt", "标注任务关联音频不匹配")
	}
	d, err := s.Document(ctx, owner, id)
	if err != nil {
		return p, err
	}
	w, err := s.Waveform(ctx, owner, id)
	if err != nil {
		return p, err
	}
	p.AssetDisplayName = a.DisplayName
	p.OriginalFilename = a.OriginalFilename
	p.MIMEType = a.MIMEType
	p.ByteSize = a.ByteSize
	p.DocumentRevision = d.Revision
	p.SegmentCount = len(d.Segments)
	p.WaveformReady = len(w.Peaks) > 0
	for _, segment := range d.Segments {
		if segment.Status == "reviewed" {
			p.ReviewedCount++
		}
	}
	if p.CreatedAt, err = timestamp(created); err != nil {
		return p, err
	}
	if p.UpdatedAt, err = timestamp(updated); err != nil {
		return p, err
	}
	p.Preview, err = preview(w, d, p.Duration)
	return p, err
}
func (s *Store) Projects(ctx context.Context, owner, search string, lookup LookupAudio) ([]Project, error) {
	if utf8.RuneCountInString(search) > 255 {
		return nil, fault.New(422, "validation", "搜索内容过长")
	}
	search = textutil.Trim(search)
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM audio_annotation_projects WHERE owner_user_id=? AND lower(title) LIKE lower(?) ORDER BY updated_at DESC,created_at DESC", owner, "%"+search+"%")
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	result := make([]Project, 0, len(ids))
	for _, id := range ids {
		p, err := s.Project(ctx, owner, id, lookup)
		if err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, nil
}
func (s *Store) Rename(ctx context.Context, owner, id, title string, expected int64, lookup LookupAudio, refresh func(context.Context) error) (Project, error) {
	if expected < 0 || utf8.RuneCountInString(title) > 120 || textutil.Trim(title) == "" {
		return Project{}, fault.New(422, "validation", "任务名称或修订版本无效")
	}
	if refresh == nil {
		return Project{}, fault.New(503, "core_identity_unavailable", "任务重命名缺少当前授权")
	}
	var n int64
	err := sqlite.Transaction(ctx, s.db, func(tx *sql.Tx) error {
		if err := refresh(ctx); err != nil {
			return err
		}
		r, err := tx.ExecContext(ctx, "UPDATE audio_annotation_projects SET title=?,revision=revision+1,updated_at=? WHERE owner_user_id=? AND id=? AND revision=?", textutil.Trim(title), s.clock(), owner, id, expected)
		if err != nil {
			return err
		}
		n, err = r.RowsAffected()
		if err != nil {
			return err
		}
		return refresh(ctx)
	})
	if err != nil {
		return Project{}, err
	}
	current, err := s.Project(ctx, owner, id, lookup)
	if err != nil {
		return current, err
	}
	if err := refresh(ctx); err != nil {
		return Project{}, err
	}
	if n != 1 {
		return current, conflict(expected, current.Revision, current)
	}
	return current, nil
}
