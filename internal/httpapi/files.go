package httpapi

import (
	"github.com/future-props-lab/audio-annotation/internal/media"
	"github.com/future-props-lab/fpl-core/apphost/assetapi"
	"net/http"
)

type Files struct{ Store *media.Store }

func (f Files) Install(mux *http.ServeMux) { (assetapi.Content{Store: f.Store}).Install(mux) }
