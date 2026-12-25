package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

// containerRef names one container a stack started, before it's inspected: the compose service label (or the
// slug for a run stack) and the container name docker actually gave it.
type containerRef struct {
	name          string
	containerName string
}

// composePSEntry is one container in `docker compose ps -a --format json` output.
type composePSEntry struct {
	Name    string `json:"Name"`
	Service string `json:"Service"`
	// Labels is one string, "a=b,c=d", from compose 2.21 on; an older one prints none.
	Labels json.RawMessage `json:"Labels"`
}

// oneOff says that `docker compose run` started it: a person's command, which carries its service's name but serves nothing.
func (e composePSEntry) oneOff() bool {
	return bytes.Contains(e.Labels, []byte(composeOneOffLabel+"=True"))
}

// inspectResult is the subset of `docker inspect --format '{{json .}}'` the observation report reads.
type inspectResult struct {
	Config struct {
		Image       string             `json:"Image"`
		Healthcheck *healthcheckConfig `json:"Healthcheck"`
	} `json:"Config"`
	HostConfig struct {
		RestartPolicy struct {
			Name string `json:"Name"`
		} `json:"RestartPolicy"`
	} `json:"HostConfig"`
	State struct {
		Status   string `json:"Status"`
		ExitCode int    `json:"ExitCode"`
		Health   *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
	NetworkSettings struct {
		Networks map[string]struct {
			IPAddress string `json:"IPAddress"`
		} `json:"Networks"`
		Ports map[string][]struct {
			HostPort string `json:"HostPort"`
		} `json:"Ports"`
	} `json:"NetworkSettings"`
}

// observeTimeout bounds a report, which a cancel no longer ends.
const observeTimeout = 2 * time.Minute

// observe builds the deploy_result services report (spec §4 step 3): every container the stack's strategy
// started, each inspected for its live status, networks and ports. An inspect failure is logged and
// that container is skipped — the deploy already succeeded, a thin report beats failing a healthy deploy — and whole is
// then false.
func (e *ShellExecutor) observe(ctx context.Context, req DeployRequestedEvent) (services []ObservedService, whole bool) {
	// A job ended after its new version had taken over is still healthy, and its page must show what runs.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), observeTimeout)
	defer cancel()
	refs, whole := e.containerRefs(ctx, req)
	services = make([]ObservedService, 0, len(refs))
	for _, ref := range refs {
		svc, err := e.inspectService(ctx, ref)
		if err != nil {
			e.log.Warn("observation inspect failed", "container", ref.containerName, "error", err)
			whole = false
			continue
		}
		services = append(services, svc)
	}
	return services, whole
}

// containerRefs lists the containers a strategy started: one compose ps row per service, or the run stack's
// single container named after its slug. A compose ps failure is logged and yields an empty (not fatal) report; whole is
// false when a container may be missing.
func (e *ShellExecutor) containerRefs(ctx context.Context, req DeployRequestedEvent) (refs []containerRef, whole bool) {
	if req.Strategy != "compose" {
		return []containerRef{{name: req.StackSlug, containerName: req.StackSlug}}, true
	}
	out, err := e.output(ctx, "docker", "compose", "-p", req.StackSlug, "ps", "-a", "--format", "json")
	if err != nil {
		e.log.Warn("compose ps failed", "stack", req.StackSlug, "error", err)
		return nil, false
	}
	whole = true
	dec := json.NewDecoder(strings.NewReader(out))
	for dec.More() {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			e.log.Warn("compose ps output unparsable", "stack", req.StackSlug, "error", err)
			return refs, false
		}
		entries, err := composePSEntries(raw)
		if err != nil {
			e.log.Warn("compose ps entry unparsable", "stack", req.StackSlug, "entry", string(raw), "error", err)
			whole = false
			continue
		}
		for _, entry := range entries {
			if entry.oneOff() {
				continue
			}
			refs = append(refs, containerRef{name: entry.Service, containerName: entry.Name})
		}
	}
	return refs, whole
}

// composePSEntries reads one `compose ps --format json` value: an object per line on 2.21+, one array before.
func composePSEntries(raw json.RawMessage) ([]composePSEntry, error) {
	if raw[0] == '[' {
		var entries []composePSEntry
		err := json.Unmarshal(raw, &entries)
		return entries, err
	}
	var entry composePSEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, err
	}
	return []composePSEntry{entry}, nil
}

// inspectService runs `docker inspect` on one container and builds its report entry.
func (e *ShellExecutor) inspectService(ctx context.Context, ref containerRef) (ObservedService, error) {
	out, err := e.output(ctx, "docker", "inspect", "--format", "{{json .}}", ref.containerName)
	if err != nil {
		return ObservedService{}, err
	}
	var res inspectResult
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		return ObservedService{}, fmt.Errorf("parse inspect output: %w", err)
	}
	healthcheck := res.Config.Healthcheck.present()
	return ObservedService{
		Name:          ref.name,
		ContainerName: ref.containerName,
		Image:         res.Config.Image,
		Status:        containerStatus(res),
		Networks:      containerNetworks(res),
		Ports:         containerPorts(res),
		Healthcheck:   &healthcheck,
		Done:          res.State.Status == "exited" && res.State.ExitCode == 0 && res.HostConfig.RestartPolicy.Name == jobPolicy,
	}, nil
}

// containerStatus maps docker's raw state into the report vocabulary (running|healthy|exited); a health check
// promotes "running" to "healthy", anything else docker reports (paused, restarting, dead...) falls back to "exited".
func containerStatus(res inspectResult) string {
	if res.State.Health != nil && res.State.Health.Status == "healthy" {
		return "healthy"
	}
	if res.State.Status == "running" {
		return "running"
	}
	return "exited"
}

// containerNetworks lists a container's joined networks, sorted by name for a deterministic report.
func containerNetworks(res inspectResult) []ObservedNetwork {
	names := make([]string, 0, len(res.NetworkSettings.Networks))
	for name := range res.NetworkSettings.Networks {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]ObservedNetwork, 0, len(names))
	for _, name := range names {
		out = append(out, ObservedNetwork{Name: name, Address: res.NetworkSettings.Networks[name].IPAddress})
	}
	return out
}

// containerPorts lists published bindings as "host:container/proto" and ports reachable only on the container's
// networks as "container/proto", sorted by container port for determinism.
func containerPorts(res inspectResult) []string {
	keys := make([]string, 0, len(res.NetworkSettings.Ports))
	for key := range res.NetworkSettings.Ports {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var out []string
	seen := map[string]bool{}
	for _, key := range keys {
		proto := "tcp"
		containerPort := key
		if idx := strings.IndexByte(key, '/'); idx >= 0 {
			containerPort, proto = key[:idx], key[idx+1:]
		}
		published := false
		for _, binding := range res.NetworkSettings.Ports[key] {
			if binding.HostPort == "" {
				continue
			}
			published = true
			// Docker reports one binding per host address (0.0.0.0 and ::), which is the same port twice here.
			entry := fmt.Sprintf("%s:%s/%s", binding.HostPort, containerPort, proto)
			if seen[entry] {
				continue
			}
			seen[entry] = true
			out = append(out, entry)
		}
		if !published {
			out = append(out, containerPort+"/"+proto)
		}
	}
	return out
}
