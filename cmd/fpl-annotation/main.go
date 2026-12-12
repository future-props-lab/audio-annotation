// fpl-annotation is the native Go application entry; business handlers remain application-owned.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"github.com/future-props-lab/audio-annotation/internal/httpapi"
	"github.com/future-props-lab/audio-annotation/internal/media"
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/audio-annotation/internal/storage"
	"github.com/future-props-lab/audio-annotation/internal/transcription"
	"github.com/future-props-lab/fpl-core/packages/go/apphost"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/assetapi"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/dispatch"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediarender"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/mediatools"
	"github.com/future-props-lab/fpl-core/packages/go/apphost/retention"
	"github.com/future-props-lab/fpl-core/packages/go/embedded"
)

func definition() apphost.Definition {
	return apphost.Definition{ApplicationID: "dsh-audio-annotation", DisplayName: "录音标注工坊", HomePath: "/apps/audio-annotation", Version: "0.6.0-dev", Port: 9366, Editors: true, Embedded: embedded.Provider{}, Upgrade: schema.Upgrade, Initialize: func(ctx context.Context, root string) error {
		if err := schema.Initialize(ctx, root); err != nil {
			return err
		}
		if err := dispatch.Initialize(ctx, root); err != nil {
			return err
		}
		return os.Mkdir(filepath.Join(root, "staging"), 0700)
	}, Open: func(ctx context.Context, runtime apphost.Runtime) (http.Handler, func() error, error) {
		db, err := schema.Open(ctx, runtime.Root, "annotation")
		if err != nil {
			return nil, nil, err
		}
		assetsDB, err := schema.Open(ctx, runtime.Root, "assets")
		if err != nil {
			db.Close()
			return nil, nil, err
		}
		renderDB, err := schema.Open(ctx, runtime.Root, "rendering")
		if err != nil {
			db.Close()
			assetsDB.Close()
			return nil, nil, err
		}
		dispatchDB, err := dispatch.Open(ctx, runtime.Root)
		if err != nil {
			renderDB.Close()
			assetsDB.Close()
			db.Close()
			return nil, nil, err
		}
		cleanup := func() error { return errors.Join(dispatchDB.Close(), renderDB.Close(), assetsDB.Close(), db.Close()) }
		assets, err := media.New(ctx, assetsDB, filepath.Join(runtime.Root, "assets"))
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		references, err := retention.New(db, assets, "annotation_reference_mutations", "annotation")
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := references.RecoverExclusive(ctx); err != nil {
			cleanup()
			return nil, nil, err
		}
		if err := references.ResumePending(ctx); err != nil {
			cleanup()
			return nil, nil, err
		}
		workerContext, cancelWorker := context.WithCancel(context.Background())
		var worker sync.WaitGroup
		worker.Go(func() { references.Run(workerContext) })
		worker.Go(func() { assets.RunCleanup(workerContext) })
		closeApplication := func() error { cancelWorker(); worker.Wait(); return cleanup() }
		lookup := func(ctx context.Context, owner, id string) (storage.SourceAudio, error) {
			a, err := assets.Describe(ctx, owner, id)
			return storage.SourceAudio{ID: a.ID, DisplayName: a.DisplayName, OriginalFilename: a.OriginalFilename, MIMEType: a.MIMEType, ByteSize: a.ByteSize}, err
		}
		runtime.Editors.Configure(httpapi.EditorFlush, (storage.StopChecks{Business: db, Files: assetsDB, Rendering: renderDB, References: references, Dispatch: dispatchDB}).Blockers)
		mux := http.NewServeMux()
		store := storage.New(db)
		store.References = references
		(apphost.ProjectFileBrowser{Projects: store.FileProjects}).Install(mux)
		annotation := httpapi.Annotation{
			Store: store, Audio: lookup, Files: assets, Tools: mediatools.Discover(),
			Staging: filepath.Join(runtime.Root, "staging"), Authority: runtime.Core,
			Transcription:        &transcription.Service{Store: dispatchDB, Core: runtime.Core},
			TranscriptionImports: runtime.Core,
		}
		annotation.Install(mux)
		annotation.InstallGalgamePeer(runtime.Peers)
		(assetapi.Content{Store: assets, Renderer: mediarender.FromEnvironment(os.Getenv)}).Install(mux)
		(assetapi.Library{Store: assets}).Install(mux)
		(httpapi.Models{Core: runtime.Core}).Install(mux)
		if err := httpapi.InstallAssistantOperations(mux, runtime.Peers); err != nil {
			return nil, nil, errors.Join(err, closeApplication())
		}
		return mux, closeApplication, nil
	}}
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := apphost.Run(ctx, os.Args[1:], definition()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
