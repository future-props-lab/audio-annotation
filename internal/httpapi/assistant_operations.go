package httpapi

import (
	"net/http"

	"github.com/future-props-lab/fpl-core/packages/go/apphost"
)

// InstallAssistantOperations reuses this workshop's owner-scoped project reads.
func InstallAssistantOperations(mux *http.ServeMux, peers ...*apphost.PeerRoutes) error {
	return apphost.InstallAssistantOperations(mux, []apphost.ReadOperation{
		{ID: "annotation.list_projects", Resource: "annotation", Path: "/v1/audio-annotation/projects", Summary: "列出本账号录音标注项目", Query: []string{"query"}},
		{ID: "annotation.get_project", Resource: "annotation", Path: "/v1/audio-annotation/projects/{project_id}", Summary: "读取本账号录音标注项目", Project: true},
	}, peers...)
}
