package v1

import (
	"encoding/json"
	"testing"

	"github.com/muety/wakapi/models"
	"github.com/stretchr/testify/assert"
)

func TestHeartbeatsToCompat_AITokens(t *testing.T) {
	out := HeartbeatsToCompat([]*models.Heartbeat{{
		ID:                  1,
		AIInputTokens:       10,
		AIOutputTokens:      20,
		AICachedInputTokens: 3000,
	}})
	assert.Len(t, out, 1)
	assert.Equal(t, 3000, out[0].AICachedInputTokens)

	raw, err := json.Marshal(out[0])
	assert.NoError(t, err)
	assert.Contains(t, string(raw), `"ai_cached_input_tokens":3000`)
}

func TestHeartbeatEntry_TelemetryKeepsAICacheWriteTokens(t *testing.T) {
	writes := 700
	var entry HeartbeatEntry
	entry.SetTelemetry(&models.Heartbeat{AIInputTokens: 10, AICacheWriteTokens: &writes})
	raw, err := json.Marshal(entry)
	assert.NoError(t, err)
	assert.Contains(t, string(raw), `"ai_cache_write_tokens":700`)

	var imported models.Heartbeat
	entry.ApplyTelemetry(&imported)
	if assert.NotNil(t, imported.AICacheWriteTokens) {
		assert.Equal(t, 700, *imported.AICacheWriteTokens)
	}

	var unreported HeartbeatEntry
	unreported.SetTelemetry(&models.Heartbeat{AIInputTokens: 10})
	raw, err = json.Marshal(unreported)
	assert.NoError(t, err)
	assert.NotContains(t, string(raw), "ai_cache_write_tokens", "not reported stays distinct from zero")
}

func TestHeartbeatsToCompat_AIPromptLength(t *testing.T) {
	out := HeartbeatsToCompat([]*models.Heartbeat{{
		ID:             1,
		AIPromptLength: 40,
	}})
	assert.Len(t, out, 1)
	assert.Equal(t, 40, out[0].AIPromptLength)

	raw, err := json.Marshal(out[0])
	assert.NoError(t, err)
	assert.Contains(t, string(raw), `"ai_prompt_length":40`)
}
