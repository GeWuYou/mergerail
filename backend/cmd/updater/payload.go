package main

import (
	"sort"
	"strings"
)

type extraNetwork struct {
	name string
	ep   EndpointConfig
}

func buildCreatePayload(inspect ContainerInspect, newImage string) (map[string]any, []extraNetwork) {
	body := make(map[string]any, len(inspect.Config)+2)
	shortID := inspect.ID
	if len(shortID) > 12 {
		shortID = shortID[:12]
	}
	for k, v := range inspect.Config {
		if skipOrCleanConfigField(body, k, v, shortID) {
			continue
		}
		body[k] = v
	}
	body["Image"] = newImage
	if inspect.HostConfig != nil {
		body["HostConfig"] = inspect.HostConfig
	}

	netCfg, extras := buildCreateNetworks(inspect, shortID)
	if netCfg != nil {
		body["NetworkingConfig"] = netCfg
	}
	return body, extras
}

func skipOrCleanConfigField(body map[string]any, key string, val any, shortID string) bool {
	switch key {
	case "Hostname":
		hs, ok := val.(string)
		return ok && shortID != "" && hs == shortID
	case "MacAddress":
		return true
	case "Labels":
		if labels, ok := val.(map[string]any); ok {
			body[key] = stripOCILabels(labels)
			return true
		}
	}
	return false
}

func stripOCILabels(labels map[string]any) map[string]any {
	cleaned := make(map[string]any, len(labels))
	for lk, lv := range labels {
		if strings.HasPrefix(lk, "org.opencontainers.image.") {
			continue
		}
		cleaned[lk] = lv
	}
	return cleaned
}

func buildCreateNetworks(inspect ContainerInspect, shortID string) (map[string]any, []extraNetwork) {
	networkMode := ""
	if inspect.HostConfig != nil {
		if nm, ok := inspect.HostConfig["NetworkMode"].(string); ok {
			networkMode = strings.TrimSpace(nm)
		}
	}
	modeLower := strings.ToLower(networkMode)
	if modeLower == "host" || modeLower == "none" || strings.HasPrefix(modeLower, "container:") {
		return nil, nil
	}

	netNames := make([]string, 0, len(inspect.NetworkSettings.Networks))
	for name := range inspect.NetworkSettings.Networks {
		netNames = append(netNames, name)
	}
	sort.Strings(netNames)
	if len(netNames) == 0 {
		return nil, nil
	}

	primary := netNames[0]
	if _, exists := inspect.NetworkSettings.Networks[networkMode]; networkMode != "" && exists {
		primary = networkMode
	}
	netCfg := map[string]any{
		"EndpointsConfig": map[string]EndpointConfig{
			primary: sanitizeEndpoint(inspect.NetworkSettings.Networks[primary], shortID),
		},
	}
	var extras []extraNetwork
	for _, name := range netNames {
		if name == primary {
			continue
		}
		extras = append(extras, extraNetwork{
			name: name,
			ep:   sanitizeEndpoint(inspect.NetworkSettings.Networks[name], shortID),
		})
	}
	return netCfg, extras
}

func sanitizeEndpoint(ep EndpointConfig, oldShortID string) EndpointConfig {
	out := EndpointConfig{IPAMConfig: ep.IPAMConfig}
	for _, a := range ep.Aliases {
		if oldShortID != "" && a == oldShortID {
			continue
		}
		out.Aliases = append(out.Aliases, a)
	}
	return out
}
