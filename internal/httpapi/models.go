package httpapi

import (
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/core-client"
	"github.com/future-props-lab/fpl-core/packages/go/toolkit/jsonio"
)

type Models struct{ Core *client.Client }

func (m Models) Install(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/model-test/transcription-options", handle(func(w http.ResponseWriter, r *http.Request) error {
		p, err := principal(r, false)
		if err != nil {
			return err
		}
		options, err := m.Core.ModelOptions(r.Context(), p.Token)
		if err != nil {
			return err
		}
		jsonio.Write(w, 200, options.Transcription)
		return nil
	}))
}
