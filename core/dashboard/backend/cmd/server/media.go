package main

import (
	"log/slog"
	"net/http"

	"alfheim/dashboard/internal/features/integrations/jellyfin"
	"alfheim/dashboard/internal/features/integrations/media"
	"alfheim/dashboard/internal/features/integrations/navidrome"
	"alfheim/dashboard/internal/features/plugins"
)

// mediaPlugins constructs the media server plugins (#961). client is the
// netguard client every plugin request goes through.
func mediaPlugins(client *http.Client) []plugins.Plugin {
	return []plugins.Plugin{jellyfin.New(client), navidrome.New(client)}
}

// newMediaService reads now playing from, and controls, the media plugins
// registered in pluginSvc; the media API and the kiosk summary share it.
func newMediaService(pluginSvc *plugins.Service, log *slog.Logger) *media.Service {
	return media.NewService(pluginSvc, pluginSvc.Registry(), plugins.DefaultTimeout, log)
}
