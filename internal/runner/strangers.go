package runner

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// stranger is an error when the container that has a run stack's name neither says that it is the stack's nor is claimed for it
// by the server, which knows its containers from before the label and those it imported (ADR 0603). A nil claimed is a server
// that does not say, and then the container may be the stack's own.
func stranger(all []ownedContainer, slug string, claimed []string) error {
	if claimed == nil || slices.Contains(claimed, slug) || !slices.ContainsFunc(all, func(c ownedContainer) bool { return c.name == slug && c.owner == "" }) {
		return nil
	}
	return fmt.Errorf("the container %[1]s on this machine is not one Nexul made for this stack, so it was left alone and nothing was deployed. Rename it with docker rename %[1]s <new name> or remove it with docker rm -f %[1]s, or make this stack under another name, then deploy again", slug)
}

// refuseStrangersProject is an error when somebody else's compose project has the stack's name: compose tells projects apart by
// name alone, so its up would replace that project's containers and remove those the stack has no service for. A finished
// `docker compose run` stands in no deploy's way.
func (e *ShellExecutor) refuseStrangersProject(ctx context.Context, slug string, claimed []string) error {
	theirs, err := e.strangersProject(ctx, slug, claimed)
	if err != nil {
		return err
	}
	theirs = slices.DeleteFunc(theirs, func(c projectContainer) bool { return c.oneOff })
	if len(theirs) == 0 {
		return nil
	}
	return fmt.Errorf("a compose project named %s that Nexul did not start is on this machine, with the containers %s, so it was left alone and nothing was deployed. Take it down with docker compose -p %s down, or make this stack under another name, then deploy again", slug, strings.Join(names(theirs), ", "), slug)
}

type projectContainer struct {
	name   string
	oneOff bool
}

func names(containers []projectContainer) []string {
	out := make([]string, len(containers))
	for i, c := range containers {
		out[i] = c.name
	}
	return out
}

// strangersProject lists the containers of the compose project named slug when none of them is the stack's, which are then
// somebody else's. One that is makes the whole project the stack's, since a deploy that finds a stranger's starts nothing: compose
// leaves a service that did not change as it was, so an imported project keeps containers from the folder it came from. A
// container is the stack's when it was started from a folder deploys start the stack from or the server claims it. There are no
// strangers when claimed is nil, or has the slug, for a project Nexul has had up here before.
func (e *ShellExecutor) strangersProject(ctx context.Context, slug string, claimed []string) ([]projectContainer, error) {
	if claimed == nil || slices.Contains(claimed, slug) {
		return nil, nil
	}
	out, err := e.output(ctx, "docker", "ps", "-a", "--filter", "label="+composeProjectLabel+"="+slug,
		"--format", `{{.Names}}|{{.Label "`+composeOneOffLabel+`"}}|{{.Label "com.docker.compose.project.working_dir"}}`)
	if err != nil {
		return nil, fmt.Errorf("look for a compose project of the stack's name: %w", err)
	}
	var theirs []projectContainer
	for line := range strings.Lines(out) {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), "|")
		oneOff, dir, _ := strings.Cut(rest, "|")
		if name == "" {
			continue
		}
		if inStacksFolder(slug, dir) || slices.Contains(claimed, name) {
			return nil, nil
		}
		theirs = append(theirs, projectContainer{name: name, oneOff: oneOff == "True"})
	}
	return theirs, nil
}

// inStacksFolder is startedByNexul under any root, since a machine's may have been changed after the project was started.
func inStacksFolder(slug, dir string) bool {
	path := filepath.ToSlash(dir) + "/"
	return strings.Contains(path, "/stacks/"+slug+"/repo/") || strings.HasSuffix(path, "/stacks/"+slug+"/template/")
}
