package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assets"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/fault"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

var peerSourceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
var peerAudioSHA = regexp.MustCompile(`^[0-9a-f]{64}$`)

const maxPeerAudio int64 = 8 << 30

// InstallGalgamePeer exposes only provider-owned read capabilities. These are
// deliberately absent from the ordinary browser router.
func (a Annotation) InstallGalgamePeer(peers *apphost.PeerRoutes) {
	if peers == nil {
		return
	}
	callers := []string{"dsh-galgame-workshop"}
	wrap := func(next func(http.ResponseWriter, *http.Request, apphost.Principal) error) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := func() error {
				p, err := principal(r, false)
				if err != nil {
					return err
				}
				if p.Actor.Purpose != "studio" {
					return fault.New(403, "galgame_annotation_forbidden", "当前交接不能读取标注")
				}
				for _, key := range []string{"galgame", "source"} {
					if !peerSourceID.MatchString(r.PathValue(key)) {
						return fault.New(404, "not_found", "标注来源不存在")
					}
				}
				return next(w, r, p)
			}()
			if err != nil {
				fault.WriteProblem(w, r, err)
			}
		})
	}
	peers.Handle("GET", "/_internal/v1/galgame-annotation-source/{galgame}/{source}", "annotation", callers, 0, wrap(func(w http.ResponseWriter, r *http.Request, p apphost.Principal) error {
		value, err := a.Store.GalgameSource(r.Context(), p.OwnerID, r.PathValue("source"))
		if err != nil {
			return err
		}
		if err := p.Refresh(r.Context()); err != nil {
			return err
		}
		jsonio.Write(w, 200, value)
		return nil
	}))
	audio := func(original bool) http.Handler {
		return wrap(func(w http.ResponseWriter, r *http.Request, p apphost.Principal) error {
			if !peerSourceID.MatchString(r.PathValue("asset")) {
				return fault.New(404, "source_audio_missing", "广播剧源音频不可用")
			}
			if original && !peerAudioSHA.MatchString(r.PathValue("sha")) {
				return fault.New(404, "source_audio_missing", "广播剧源音频不可用")
			}
			file, asset, checksum, err := a.galgameAudio(r.Context(), p.OwnerID, r.PathValue("source"), r.PathValue("asset"))
			if err != nil {
				return err
			}
			defer file.Close()
			if original && checksum != r.PathValue("sha") {
				return fault.New(409, "source_audio_changed", "广播剧源音频摘要已变化")
			}
			if err := a.Store.GalgameAudioBinding(r.Context(), p.OwnerID, r.PathValue("source"), asset.ID); err != nil {
				return err
			}
			if err := p.Refresh(r.Context()); err != nil {
				return err
			}
			if !original {
				jsonio.Write(w, 200, map[string]string{"sha256": checksum})
				return nil
			}
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return err
			}
			w.Header().Set("Cache-Control", "private, no-store")
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", strconv.FormatInt(asset.ByteSize, 10))
			// Headers already bind the exact length. A failed stream must end
			// short; appending a JSON problem would corrupt original bytes.
			_, _ = io.CopyBuffer(w, io.LimitReader(file, asset.ByteSize), make([]byte, 128<<10))
			return nil
		})
	}
	const base = "/_internal/v1/galgame-annotation-audio/{galgame}/{source}/{asset}"
	peers.Handle("GET", base, "assets", callers, 0, audio(false))
	peers.Handle("GET", base+"/original/{sha}", "assets", callers, 0, audio(true))
}
func (a Annotation) galgameAudio(ctx context.Context, owner, project, id string) (*os.File, assets.Asset, string, error) {
	if a.Files == nil {
		return nil, assets.Asset{}, "", fault.New(503, "source_audio_unavailable", "原音频存储未连接")
	}
	if err := a.Store.GalgameAudioBinding(ctx, owner, project, id); err != nil {
		return nil, assets.Asset{}, "", err
	}
	file, asset, err := a.Files.Content(ctx, owner, id)
	if err != nil {
		return nil, asset, "", err
	}
	failed := true
	defer func() {
		if failed {
			file.Close()
		}
	}()
	if asset.Kind != "audio" || asset.ByteSize < 1 || asset.ByteSize > maxPeerAudio || asset.ProjectID.Valid || asset.GalgameProjectID.Valid || asset.VideoProjectID.Valid || asset.MotionProjectID.Valid {
		return nil, asset, "", fault.New(404, "source_audio_missing", "广播剧源音频不可用")
	}
	digest := sha256.New()
	buffer := make([]byte, 128<<10)
	reader := io.LimitReader(file, asset.ByteSize+1)
	var count int64
	for {
		if err := ctx.Err(); err != nil {
			return nil, asset, "", err
		}
		n, err := reader.Read(buffer)
		count += int64(n)
		if n > 0 {
			_, _ = digest.Write(buffer[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, asset, "", err
		}
	}
	if count != asset.ByteSize {
		return nil, asset, "", fault.New(409, "source_audio_changed", "广播剧源音频大小已变化")
	}
	failed = false
	return file, asset, hex.EncodeToString(digest.Sum(nil)), nil
}
