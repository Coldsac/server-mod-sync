package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const apiEndpoint = "https://api.ficsit.app/v2/query"

// versionQuery asks getModByReference for one exact version. The version
// argument is an equality lookup on the stored SemVer. resolveModVersions is
// the other query the design names; against the live API it returned an
// internal error for ContentLib 1.10.0, so this launcher uses the lookup that
// returned that version.
const versionQuery = `query($modReference: ModReference!, $version: String!) {
  getModByReference(modReference: $modReference) {
    mod_reference
    name
    version(version: $version) {
      version
      approved
      required_on_remote
      game_version
      targets { targetName link }
      dependencies { mod_reference condition optional }
    }
  }
}`

type apiClient struct {
	endpoint string
	http     *http.Client
}

func newAPIClient(endpoint string) *apiClient {
	if endpoint == "" {
		endpoint = apiEndpoint
	}
	return &apiClient{
		endpoint: endpoint,
		http:     &http.Client{Timeout: 30 * time.Second},
	}
}

type modVersion struct {
	Version          string      `json:"version"`
	Approved         bool        `json:"approved"`
	RequiredOnRemote bool        `json:"required_on_remote"`
	GameVersion      string      `json:"game_version"`
	Targets          []modTarget `json:"targets"`
	Dependencies     []modDep    `json:"dependencies"`
}

type modTarget struct {
	TargetName string `json:"targetName"`
	Link       string `json:"link"`
}

type modDep struct {
	ModReference string `json:"mod_reference"`
	Condition    string `json:"condition"`
	Optional     bool   `json:"optional"`
}

// resolution is one manifest row after the API call. modFound false means the
// reference is not on ficsit.app. modFound true and version nil means the
// reference exists and that exact SemVer does not.
type resolution struct {
	reference string
	pinned    string
	modFound  bool
	name      string
	version   *modVersion
}

type gqlResponse struct {
	Data struct {
		Mod *struct {
			ModReference string      `json:"mod_reference"`
			Name         string      `json:"name"`
			Version      *modVersion `json:"version"`
		} `json:"getModByReference"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func (c *apiClient) lookup(ctx context.Context, reference, pinned string) (resolution, error) {
	body, err := json.Marshal(map[string]any{
		"query": versionQuery,
		"variables": map[string]string{
			"modReference": reference,
			"version":      pinned,
		},
	})
	if err != nil {
		return resolution{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return resolution{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return resolution{}, fmt.Errorf("query %s: %w", reference, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return resolution{}, fmt.Errorf("read %s: %w", reference, err)
	}
	if resp.StatusCode != http.StatusOK {
		return resolution{}, fmt.Errorf("query %s: HTTP %d", reference, resp.StatusCode)
	}
	var parsed gqlResponse
	if err := json.Unmarshal(payload, &parsed); err != nil {
		return resolution{}, fmt.Errorf("decode %s: %w", reference, err)
	}
	out := resolution{reference: reference, pinned: pinned}
	if parsed.Data.Mod == nil {
		if isNotFound(parsed.Errors) {
			return out, nil
		}
		if len(parsed.Errors) > 0 {
			return resolution{}, fmt.Errorf("query %s: %s", reference, joinErrors(parsed.Errors))
		}
		return resolution{}, fmt.Errorf("query %s: empty response", reference)
	}
	out.modFound = true
	out.name = parsed.Data.Mod.Name
	out.version = parsed.Data.Mod.Version
	if out.version == nil && len(parsed.Errors) > 0 && !isNotFound(parsed.Errors) {
		return resolution{}, fmt.Errorf("query %s@%s: %s", reference, pinned, joinErrors(parsed.Errors))
	}
	return out, nil
}

func isNotFound(errs []struct {
	Message string `json:"message"`
}) bool {
	if len(errs) == 0 {
		return false
	}
	for _, err := range errs {
		msg := strings.ToLower(err.Message)
		if strings.Contains(msg, "not found") {
			return true
		}
	}
	return false
}

func joinErrors(errs []struct {
	Message string `json:"message"`
}) string {
	parts := make([]string, 0, len(errs))
	for _, err := range errs {
		if err.Message != "" {
			parts = append(parts, err.Message)
		}
	}
	return strings.Join(parts, "; ")
}
