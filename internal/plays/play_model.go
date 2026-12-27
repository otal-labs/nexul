package plays

import (
	"fmt"
	"strings"

	"github.com/otal-labs/nexul/internal/harness"
	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
)

// ModelPick is the model a play's runs use with its provider and options, one value so that no save mixes two; zero
// leaves the run to the project's, then the person's (ADR 0609).
type ModelPick struct {
	Provider string                  `json:"provider,omitempty" jsonschema:"Its id in computer_list, such as claudeAgent."`
	Model    string                  `json:"model,omitempty" jsonschema:"Such as claude-opus-5-6."`
	Options  []harness.OptionSetting `json:"options,omitempty" jsonschema:"As play_run's model_options."`
}

// clean trims m and refuses half a pick, which the next level down would fill with another provider's model.
func (m ModelPick) clean() (ModelPick, error) {
	options, err := harness.CleanOptions(m.Options)
	if err != nil {
		return ModelPick{}, err
	}
	out := ModelPick{Provider: strings.TrimSpace(m.Provider), Model: strings.TrimSpace(m.Model), Options: options}
	if out.Provider == "" && out.Model == "" && len(options) == 0 {
		return ModelPick{}, nil
	}
	if out.Provider == "" || out.Model == "" {
		return ModelPick{}, fmt.Errorf("%w: a play's model needs both its provider and its model; leave out both for the project's", apperrs.ErrInvalid)
	}
	return out, nil
}

// text is m as one line of the play's history, "" for none.
func (m ModelPick) text() string {
	if m.Model == "" {
		return ""
	}
	parts := []string{m.Provider + " " + m.Model}
	for _, o := range m.Options {
		parts = append(parts, fmt.Sprintf("%s %v", o.ID, o.Value))
	}
	return strings.Join(parts, ", ")
}

// orModelOf takes play's model when the press named neither a provider nor a model, ahead of the project's (ADR 0609).
func (c HarnessChoice) orModelOf(play *Play) HarnessChoice {
	if c.Provider == "" && c.Model == "" {
		c.Provider, c.Model, c.ModelOptions = play.Model.Provider, play.Model.Model, play.Model.Options
	}
	return c
}
