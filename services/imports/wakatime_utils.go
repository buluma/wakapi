package imports

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/duke-git/lancet/v2/condition"
	"github.com/muety/wakapi/config"
	"github.com/muety/wakapi/models"
	wakatime "github.com/muety/wakapi/models/compat/wakatime/v1"
	"github.com/muety/wakapi/utils"
)

// https://wakatime.com/api/v1/users/current/machine_names
// https://pastr.de/p/v58cv0xrupp3zvyyv8o6973j
func fetchMachineNames(baseUrl, apiKey string) (map[string]*wakatime.MachineEntry, error) {
	httpClient := &http.Client{Timeout: 10 * time.Second}

	machines := make(map[string]*wakatime.MachineEntry)

	for page := 1; ; page++ {
		url := fmt.Sprintf("%s%s?page=%d", baseUrl, config.WakatimeApiMachineNamesUrl, page)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}

		req.Header.Set("Authorization", fmt.Sprintf("Basic %s", base64.StdEncoding.EncodeToString([]byte(apiKey))))

		res, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode >= 400 {
			res.Body.Close()
			return nil, fmt.Errorf("got status %d from wakatime api", res.StatusCode)
		}

		var machineData wakatime.MachineViewModel
		err = json.NewDecoder(res.Body).Decode(&machineData)
		res.Body.Close()
		if err != nil {
			return nil, err
		}

		for _, ma := range machineData.Data {
			if ma != nil {
				machines[ma.Id] = ma
			}
		}

		if page >= machineData.TotalPages {
			break
		}
	}

	return machines, nil
}

// https://wakatime.com/api/v1/users/current/user_agents
// https://pastr.de/p/05k5do8q108k94lic4lfl3pc
func fetchUserAgents(baseUrl, apiKey string) (map[string]*wakatime.UserAgentEntry, error) {
	httpClient := &http.Client{Timeout: 10 * time.Second}

	userAgents := make(map[string]*wakatime.UserAgentEntry)

	for page := 1; ; page++ {
		url := fmt.Sprintf("%s%s?page=%d", baseUrl, config.WakatimeApiUserAgentsUrl, page)
		req, err := http.NewRequest(http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}

		req.Header.Set("Authorization", fmt.Sprintf("Basic %s", base64.StdEncoding.EncodeToString([]byte(apiKey))))

		res, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode >= 400 {
			res.Body.Close()
			return nil, fmt.Errorf("got status %d from wakatime api", res.StatusCode)
		}

		var userAgentsData wakatime.UserAgentsViewModel
		err = json.NewDecoder(res.Body).Decode(&userAgentsData)
		res.Body.Close()
		if err != nil {
			return nil, err
		}

		for _, ua := range userAgentsData.Data {
			if ua != nil {
				userAgents[ua.Id] = ua
			}
		}

		if page >= userAgentsData.TotalPages {
			break
		}
	}

	return userAgents, nil
}

func mapHeartbeat(
	entry *wakatime.HeartbeatEntry,
	userAgents map[string]*wakatime.UserAgentEntry,
	machineNames map[string]*wakatime.MachineEntry,
	user *models.User,
) *models.Heartbeat {
	ua := userAgents[entry.UserAgentId]
	if ua == nil {
		// try to parse id as an actual user agent string (as returned by wakapi)
		if parsed, err := utils.ParseUserAgent(entry.UserAgentId); err == nil {
			ua = &wakatime.UserAgentEntry{
				Editor: parsed.Editor,
				Os:     parsed.OS,
			}
		} else {
			ua = &wakatime.UserAgentEntry{
				Editor: "unknown",
				Os:     "unknown",
			}
		}
	}

	ma := machineNames[entry.MachineNameId]
	if ma == nil {
		ma = &wakatime.MachineEntry{
			Id:    entry.MachineNameId,
			Value: entry.MachineNameId,
		}
	}

	// prefer the heartbeat's own ai_model (e.g. when importing from another wakapi instance), fall back to the one parsed from the user agent (e.g. when importing from wakatime.com)
	aiModel := ua.AIModel
	if entry.AIModel != "" {
		aiModel = entry.AIModel
	}
	// wakatime.com reports the model family as the editor of AI heartbeats (e.g. "Gpt"), so take editor and model from the user agent itself where it has them
	editor, aiModel := utils.NormalizeAIAttribution(ua.Editor, aiModel, condition.Ternary[bool, string](ua.Value != "", ua.Value, entry.UserAgentId))

	hb := &models.Heartbeat{
		User:            user,
		UserID:          user.ID,
		Entity:          entry.Entity,
		Type:            entry.Type,
		Category:        entry.Category,
		Project:         entry.Project,
		Branch:          entry.Branch,
		Language:        entry.Language,
		IsWrite:         entry.IsWrite,
		Editor:          editor,
		AIModel:         aiModel,
		OperatingSystem: ua.Os,
		Machine:         ma.Value,
		UserAgent:       ua.Value,
		Time:            models.CustomTime(time.Unix(0, int64(entry.Time*1e9))),
		Origin:          OriginWakatime,
		OriginId:        entry.Id,
		CreatedAt:       models.CustomTime(entry.CreatedAt),
	}
	// note: all telemetry fields are excluded from hashing, so imported heartbeats keep the same hash as before this mapping existed and duplicate detection is unchanged.
	// The one exception is an explicit human follow-up outcome, which live intake hashes as well, so an imported copy deduplicates against its source.
	entry.ApplyTelemetry(hb)
	if hb.HumanFollowUpError() != "" {
		// Live intake rejects such a heartbeat. An import cannot ask the source to resend,
		// so keep the heartbeat as an ordinary one rather than lose its time.
		hb.HumanFollowUp = nil
	}
	return hb.Hashed()
}
