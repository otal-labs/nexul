package t3rpc

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

type configProvider struct {
	InstanceID   string `json:"instanceId"`
	Driver       string `json:"driver"`
	DisplayName  string `json:"displayName"`
	Version      string `json:"version"`
	Enabled      bool   `json:"enabled"`
	Installed    bool   `json:"installed"`
	Availability string `json:"availability"`
	Auth         struct {
		Status string `json:"status"`
	} `json:"auth"`
	Models      []configModel `json:"models"`
	UsageLimits struct {
		Windows []configUsageWindow `json:"windows"`
	} `json:"usageLimits"`
}

type configUsageWindow struct {
	ID          string  `json:"id"`
	Kind        string  `json:"kind"`
	Label       string  `json:"label"`
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    string  `json:"resetsAt"`
}

// periods are the labels T3 Code gives a limit on the whole account by its kind; "Weekly · Sonnet" is one model's.
var periods = map[string]string{"session": "Session", "weekly": "Weekly", "monthly": "Monthly"}

// wholeAccount are the other labels that mean it, Grok's and Cursor's.
var wholeAccount = []string{"Subscription", "Overall"}

func usageWindow(w configUsageWindow) harness.UsageWindow {
	out := harness.UsageWindow{ID: w.ID, Label: w.Label, UsedPercent: w.UsedPercent}
	if at, err := time.Parse(time.RFC3339Nano, w.ResetsAt); err == nil {
		at = at.UTC().Truncate(time.Second)
		out.ResetsAt = &at
	}
	period := periods[w.Kind]
	if period != "" && w.Label == period || slices.Contains(wholeAccount, w.Label) {
		return out
	}
	model, ok := strings.CutPrefix(w.Label, period+" · ")
	if period != "" && ok && strings.TrimSpace(model) != "" {
		out.Model = model
		return out
	}
	// "Go · Weekly" names a plan and "Gemini · Weekly" a family of models, neither of which a run's model can be held to.
	out.ShownOnly = true
	return out
}

// signIn maps T3 Code's provider auth status; one it does not report, or a status newer than this code, is unknown.
func signIn(status string) harness.SignIn {
	switch status {
	case "authenticated":
		return harness.SignedIn
	case "unauthenticated":
		return harness.SignedOut
	}
	return harness.SignInUnknown
}

type configModel struct {
	Slug         string `json:"slug"`
	Name         string `json:"name"`
	SubProvider  string `json:"subProvider"`
	Badge        string `json:"badge"`
	IsDefault    bool   `json:"isDefault"`
	IsLegacy     bool   `json:"isLegacy"`
	Capabilities *struct {
		OptionDescriptors []optionDescriptor `json:"optionDescriptors"`
	} `json:"capabilities"`
}

type optionChoice struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	IsDefault   bool   `json:"isDefault"`
}

type optionDescriptor struct {
	ID                   string         `json:"id"`
	Label                string         `json:"label"`
	Description          string         `json:"description"`
	Type                 string         `json:"type"`
	Options              []optionChoice `json:"options"`
	CurrentValue         any            `json:"currentValue"`
	PromptInjectedValues []string       `json:"promptInjectedValues"`
}

// Providers reads usable provider instances from the handshake's config, no extra RPC.
func (c *Conn) Providers() ([]harness.Provider, error) {
	list, err := c.ProviderList()
	return list.Usable, err
}

// ProviderList reads the usable provider instances and the enabled ones whose CLI T3 Code can't find, in one decode.
func (c *Conn) ProviderList() (harness.ProviderList, error) {
	var config struct {
		Providers []configProvider `json:"providers"`
	}
	if err := json.Unmarshal(c.config, &config); err != nil {
		return harness.ProviderList{}, fmt.Errorf("decode server config providers: %w", err)
	}
	list := harness.ProviderList{Usable: make([]harness.Provider, 0, len(config.Providers))}
	for _, p := range config.Providers {
		if p.InstanceID == "" || !p.Enabled {
			continue
		}
		name := p.DisplayName
		if name == "" {
			name = p.Driver
		}
		if !p.Installed {
			list.Missing = append(list.Missing, harness.Provider{ID: p.InstanceID, Driver: p.Driver, Name: name})
			continue
		}
		if p.Availability == "unavailable" {
			continue
		}
		models := make([]harness.ProviderModel, 0, len(p.Models))
		for _, m := range p.Models {
			if m.Slug == "" {
				continue
			}
			models = append(models, providerModel(m))
		}
		var usage []harness.UsageWindow
		for _, w := range p.UsageLimits.Windows {
			usage = append(usage, usageWindow(w))
		}
		list.Usable = append(list.Usable, harness.Provider{ID: p.InstanceID, Driver: p.Driver, Name: name, Version: p.Version, SignIn: signIn(p.Auth.Status), Models: models, Usage: usage})
	}
	return list, nil
}

func providerModel(m configModel) harness.ProviderModel {
	model := harness.ProviderModel{
		Slug: m.Slug, Name: m.Name, IsDefault: m.IsDefault, SubProvider: m.SubProvider, IsNew: m.Badge == "new", IsLegacy: m.IsLegacy,
	}
	if m.Capabilities == nil {
		return model
	}
	for _, d := range m.Capabilities.OptionDescriptors {
		if option, ok := modelOption(d); ok {
			model.Options = append(model.Options, option)
		}
	}
	return model
}

// modelOption maps one descriptor; a choice T3 applies by rewriting the prompt (ultrathink) is dropped, since it only works from T3's composer.
func modelOption(d optionDescriptor) (harness.ModelOption, bool) {
	option := harness.ModelOption{ID: d.ID, Label: d.Label, Description: d.Description}
	if d.Type == string(harness.OptionSwitch) {
		option.Type = harness.OptionSwitch
		option.DefaultOn = d.CurrentValue == true
		return option, d.ID != ""
	}
	option.Type = harness.OptionSelect
	current, _ := d.CurrentValue.(string)
	marked := slices.ContainsFunc(d.Options, func(o optionChoice) bool { return o.IsDefault })
	for _, o := range d.Options {
		if slices.Contains(d.PromptInjectedValues, o.ID) {
			continue
		}
		option.Choices = append(option.Choices, harness.OptionChoice{
			ID: o.ID, Label: o.Label, Description: o.Description, IsDefault: o.IsDefault || (!marked && o.ID == current),
		})
	}
	return option, d.ID != "" && len(option.Choices) > 0
}

// DefaultModel picks providerID's default model, falling back to its first current one, so an empty model never
// reaches T3, which rejects an empty modelSelection.model as a defect.
func DefaultModel(providers []harness.Provider, providerID string) (string, error) {
	for _, p := range providers {
		if p.ID != providerID {
			continue
		}
		for _, m := range p.Models {
			if m.IsDefault {
				return m.Slug, nil
			}
		}
		for _, m := range p.Models {
			if !m.IsLegacy {
				return m.Slug, nil
			}
		}
		return "", fmt.Errorf("%w: provider %s has no models", apperrs.ErrInvalid, providerID)
	}
	return "", fmt.Errorf("%w: provider %s not found", apperrs.ErrInvalid, providerID)
}
