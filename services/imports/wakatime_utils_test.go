package imports

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/muety/wakapi/models"
	wakatime "github.com/muety/wakapi/models/compat/wakatime/v1"
	routeutils "github.com/muety/wakapi/routes/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMapHeartbeat_AiFields(t *testing.T) {
	userAgents := map[string]*wakatime.UserAgentEntry{
		"ua1": {Id: "ua1", Editor: "Claude Code", Os: "Linux", Value: "claude-code/1.0 (Linux)"},
	}

	entry := &wakatime.HeartbeatEntry{
		Id:                  "f3647f89-e255-4dd1-8fcd-e20ba8f1709b",
		Entity:              "claude-code",
		Type:                "app",
		Category:            models.HeartbeatCategoryAiCoding,
		Time:                1728422364.044,
		CreatedAt:           time.Unix(1728422364, 0),
		UserAgentId:         "ua1",
		AILineChanges:       12,
		AISession:           "657bbd5c",
		AIInputTokens:       728,
		AIOutputTokens:      436,
		AICachedInputTokens: 51000,
		AIPromptLength:      40,
		HumanLineChanges:    3,
	}

	hb := mapHeartbeat(entry, userAgents, nil, &models.User{ID: "user1"})

	assert.Equal(t, 12, hb.AILineChanges)
	assert.Equal(t, "657bbd5c", hb.AISession)
	assert.Equal(t, 728, hb.AIInputTokens)
	assert.Equal(t, 436, hb.AIOutputTokens)
	assert.Equal(t, 51000, hb.AICachedInputTokens)
	assert.Equal(t, 40, hb.AIPromptLength)
	assert.Equal(t, 3, hb.HumanLineChanges)
}

func TestMapHeartbeat_AIModel(t *testing.T) {
	userAgents := map[string]*wakatime.UserAgentEntry{
		"ua1": {Id: "ua1", AIModel: "gpt-4o"},
	}

	// heartbeat without own ai_model falls back to the one from the user agent
	hb := mapHeartbeat(&wakatime.HeartbeatEntry{UserAgentId: "ua1"}, userAgents, nil, &models.User{ID: "user1"})
	assert.Equal(t, "gpt-4o", hb.AIModel)

	// heartbeat-level ai_model (as returned by wakapi's compat endpoint) takes precedence
	hb = mapHeartbeat(&wakatime.HeartbeatEntry{UserAgentId: "ua1", AIModel: "claude-sonnet-4"}, userAgents, nil, &models.User{ID: "user1"})
	assert.Equal(t, "claude-sonnet-4", hb.AIModel)
}

// WakaTime returned the model family as the editor for AI user agents (seen in production)
func TestMapHeartbeat_AIModelFromUserAgent(t *testing.T) {
	userAgents := map[string]*wakatime.UserAgentEntry{
		"ua1": {Id: "ua1", Editor: "Gpt", Os: "Macos", Value: "wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 gpt/6-luna-high codex-vscode/0.155.0 Helium/0.14.5.1-0.14.5.1 macos-wakatime/5.28.5"},
		"ua2": {Id: "ua2", Editor: "Claude-code", Os: "Macos", Value: "wakatime/v2.26.0 (darwin-25.0.0-arm64) go1.26.6 sonnet/5 claude-code/2.1.263"},
	}

	hb := mapHeartbeat(&wakatime.HeartbeatEntry{UserAgentId: "ua1"}, userAgents, nil, &models.User{ID: "user1"})
	assert.Equal(t, "codex-vscode", hb.Editor)
	assert.Equal(t, "gpt-6-luna", hb.AIModel)

	hb = mapHeartbeat(&wakatime.HeartbeatEntry{UserAgentId: "ua2"}, userAgents, nil, &models.User{ID: "user1"})
	assert.Equal(t, "Claude-code", hb.Editor)
	assert.Equal(t, "claude-sonnet-5", hb.AIModel)

	// a specific heartbeat-level ai_model is kept
	hb = mapHeartbeat(&wakatime.HeartbeatEntry{UserAgentId: "ua2", AIModel: "claude-sonnet-4"}, userAgents, nil, &models.User{ID: "user1"})
	assert.Equal(t, "claude-sonnet-4", hb.AIModel)
}

func TestMapHeartbeat_HashUnaffectedByAiFields(t *testing.T) {
	entry1 := &wakatime.HeartbeatEntry{
		Id:          "a1",
		Entity:      "main.go",
		Type:        "file",
		Time:        1728422364.044,
		CreatedAt:   time.Unix(1728422364, 0),
		UserAgentId: "ua1",
	}
	entry2 := *entry1
	entry2.AIPromptLength = 40
	entry2.AICachedInputTokens = 51000
	entry2.AILineChanges = 12
	entry2.Lines, entry2.LineNo, entry2.CursorPos, entry2.LineAdditions, entry2.LineDeletions = 120, 7, 42, 5, 2

	hb1 := mapHeartbeat(entry1, nil, nil, &models.User{ID: "user1"})
	hb2 := mapHeartbeat(&entry2, nil, nil, &models.User{ID: "user1"})

	assert.Equal(t, hb1.Hash, hb2.Hash)
}

// telemetryFieldNames lists the heartbeat fields whose meaning is the same in Wakapi's own
// heartbeats and in the WakaTime-compatible format. AIModel is left out on purpose: the
// import prefers it over the user agent's, which is source-specific.
func telemetryFieldNames() []string {
	names := []string{"Lines", "LineNo", "CursorPos", "LineAdditions", "LineDeletions"}
	for field := range reflect.TypeFor[models.Heartbeat]().Fields() {
		name := field.Name
		if (strings.HasPrefix(name, "AI") || strings.HasPrefix(name, "Human")) && name != "AIModel" {
			names = append(names, name)
		}
	}
	return names
}

func telemetryOf(hb *models.Heartbeat) map[string]any {
	value := reflect.ValueOf(hb).Elem()
	out := make(map[string]any)
	for _, name := range telemetryFieldNames() {
		field := value.FieldByName(name)
		if field.Kind() == reflect.Pointer && !field.IsNil() {
			out[name] = field.Elem().Interface()
		} else {
			out[name] = field.Interface()
		}
	}
	return out
}

func importJSON(t *testing.T, payload []byte) *models.Heartbeat {
	t.Helper()
	var entry wakatime.HeartbeatEntry
	require.NoError(t, json.Unmarshal(payload, &entry))
	return mapHeartbeat(&entry, nil, nil, &models.User{ID: "user1"})
}

func exportJSON(t *testing.T, hb *models.Heartbeat) []byte {
	t.Helper()
	payload, err := json.Marshal(wakatime.HeartbeatsToCompat([]*models.Heartbeat{hb})[0])
	require.NoError(t, err)
	return payload
}

// telemetryFixtures returns one heartbeat with AI changes and one with an explicit follow-up
// outcome. Validation forbids both on one heartbeat, so together they cover every field.
func telemetryFixtures() []*models.Heartbeat {
	at := models.CustomTime(time.Unix(1764979200, 0))
	no := false
	return []*models.Heartbeat{
		{
			UserID: "user1", Entity: "/repo/main.go", Type: models.HeartbeatTypeFile, Category: "ai coding",
			Project: "repo", Time: at, CreatedAt: at, UserAgent: "wakatime/v1.0 (darwin) go1.27 claude-code/1.0",
			Lines: 120, LineNo: 7, CursorPos: 42, LineAdditions: 5, LineDeletions: 2,
			AILineChanges: 12, AISession: " Session-ID/42 ", AIInputTokens: 728, AIOutputTokens: 436,
			AICachedInputTokens: 51000, AICacheWriteTokens: new(900), AIPromptLength: 40, HumanLineChanges: 3,
		},
		{
			UserID: "user1", Entity: "/repo/main.go", Type: models.HeartbeatTypeFile, Category: "coding",
			Project: "repo", Time: at, CreatedAt: at, UserAgent: "wakatime/v1.0 (darwin) go1.27 vscode/1.0",
			AISession: " Session-ID/42 ", HumanFollowUp: &no,
		},
	}
}

func TestTelemetryFixturesCoverEveryField(t *testing.T) {
	covered := map[string]bool{}
	for _, fixture := range telemetryFixtures() {
		for name, value := range telemetryOf(fixture) {
			if !reflect.ValueOf(value).IsZero() || name == "HumanFollowUp" && fixture.HumanFollowUp != nil {
				covered[name] = true
			}
		}
	}
	for _, name := range telemetryFieldNames() {
		assert.True(t, covered[name], "add %s to the telemetry fixtures and to the shared mapping", name)
	}
}

func TestTelemetryRoundTripsThroughExportAndImport(t *testing.T) {
	for _, source := range telemetryFixtures() {
		source.Hashed()
		imported := importJSON(t, exportJSON(t, source))
		assert.Equal(t, telemetryOf(source), telemetryOf(imported))
		assert.Equal(t, source.Hash, imported.Hash, "an imported copy must deduplicate against its source")
	}
}

func TestTelemetryMatchesBetweenLiveIntakeAndImport(t *testing.T) {
	for _, fixture := range telemetryFixtures() {
		// Clients send the same keys as the export, without its server-side id and created_at.
		var fields map[string]any
		require.NoError(t, json.Unmarshal(exportJSON(t, fixture), &fields))
		delete(fields, "id")
		delete(fields, "created_at")
		payload, err := json.Marshal(fields)
		require.NoError(t, err)
		request := httptest.NewRequest(http.MethodPost, "/api/heartbeat", bytes.NewReader(payload))
		live, err := routeutils.ParseHeartbeats(request)
		require.NoError(t, err)
		require.Len(t, live, 1)
		require.Empty(t, live[0].HumanFollowUpError())
		live[0].UserID = "user1"
		live[0].Hashed()

		imported := importJSON(t, payload)
		assert.Equal(t, telemetryOf(live[0]), telemetryOf(imported))
		assert.Equal(t, live[0].Hash, imported.Hash)
	}
}

func TestHumanFollowUpKeepsOmittedApartFromFalse(t *testing.T) {
	plain, observed := telemetryFixtures()[1], telemetryFixtures()[1]
	plain.HumanFollowUp = nil

	assert.NotContains(t, string(exportJSON(t, plain)), "human_follow_up")
	assert.Contains(t, string(exportJSON(t, observed)), `"human_follow_up":false`)
	assert.Nil(t, importJSON(t, exportJSON(t, plain)).HumanFollowUp)
	imported := importJSON(t, exportJSON(t, observed))
	require.NotNil(t, imported.HumanFollowUp)
	assert.False(t, *imported.HumanFollowUp)
	assert.NotEqual(t, importJSON(t, exportJSON(t, plain)).Hash, imported.Hash)
}

func TestImportDropsAnInvalidFollowUpOutcome(t *testing.T) {
	invalid := telemetryFixtures()[1]
	invalid.AILineChanges = 4 // live intake rejects a follow-up outcome with AI line changes
	require.NotEmpty(t, invalid.HumanFollowUpError())
	plain := *invalid
	plain.HumanFollowUp = nil

	imported := importJSON(t, exportJSON(t, invalid))
	assert.Nil(t, imported.HumanFollowUp, "the heartbeat is kept as an ordinary one")
	assert.Equal(t, 4, imported.AILineChanges)
	assert.Equal(t, plain.Hashed().Hash, imported.Hash)
}
