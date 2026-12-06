package routes

import (
	"bytes"
	"testing"

	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	"github.com/muety/wakapi/models/view"
	"github.com/stretchr/testify/require"
)

func TestMainMenuOmitsLeaderboard(t *testing.T) {
	oldConfig, oldTemplates := config.Get(), templates
	t.Cleanup(func() {
		config.Set(oldConfig)
		templates = oldTemplates
	})
	cfg := config.Empty()
	cfg.App.LeaderboardEnabled = true
	config.Set(cfg)
	Init()

	vm := view.SetupViewModel{
		SharedLoggedInViewModel: view.SharedLoggedInViewModel{
			SharedViewModel: view.NewSharedViewModel(cfg, nil),
			User:            &models.User{ID: "menu-test"},
		},
	}
	var output bytes.Buffer
	require.NoError(t, templates["menu-main.tpl.html"].Execute(&output, vm))
	require.NotContains(t, output.String(), `href="leaderboard"`)
	require.Contains(t, output.String(), `href="summary"`)
	require.Contains(t, output.String(), `href="insights"`)
}
