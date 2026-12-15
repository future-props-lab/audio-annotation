// Package accountmigration registers the application's stopped storage adapter.
package accountmigration

import (
	"github.com/future-props-lab/audio-annotation/internal/schema"
	"github.com/future-props-lab/fpl-core/packages/go/accountmerge"
)

func Provider() accountmerge.Provider {
	return accountmerge.Provider{App: "dsh-audio-annotation", Service: "annotation", Projects: "audio_annotation_projects", Port: 9366, Open: schema.Open, Restricted: []string{}}
}
