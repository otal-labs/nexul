package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/otal-labs/nexul/internal/platform/version"
)

const (
	// builtForLabel is on each image built from a stack's Dockerfile and names the stack. A container has it from its image, so
	// it says nothing about whose the container is, as stackLabel does.
	builtForLabel = "io.nexul.built-for"
	// keptImages is how many of a stack's newest images stay.
	keptImages = 3
)

// knowsReuseImage reports whether a runner of version v starts the image of a rollback, and reads Frame.NoClone.
func knowsReuseImage(v string) bool { return v != "" && version.Newer(v, lastWithout0125) }

// deployTag matches the tag of a built image: the id of the deploy that built it, which starts with its time.
var deployTag = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// builtImage is what Docker says of one image, reached by the tag of the deploy that built it.
type builtImage struct {
	ID      string   `json:"Id"`
	Tags    []string `json:"RepoTags"`
	Digests []string `json:"RepoDigests"`
	Config  struct {
		Labels map[string]string `json:"Labels"`
	} `json:"Config"`
	deploy string
}

// reuseImage gives the image of the deploy a rollback goes back to this deploy's tag, and says whether it was there.
func (e *ShellExecutor) reuseImage(ctx context.Context, req DeployRequestedEvent, tag string, logs *logStream) bool {
	if req.ReuseImage == "" || !commitID.MatchString(req.Ref) || req.Strategy == "compose" {
		return false
	}
	old := e.imageTag(DeployRequestedEvent{StackSlug: req.StackSlug, ID: req.ReuseImage})
	if err := e.cmd(ctx, "", discardLog, "docker", "tag", old, tag); err != nil {
		logs.step(LogPhaseBuild, "the image "+old+" is gone from this machine: building its commit again")
		return false
	}
	logs.step(LogPhaseBuild, "the image "+old+" is still on this machine: nothing to build")
	return true
}

// removeOldImages removes the images earlier deploys of req's stack built, but for the newest, the ones a rollback would use and
// any that is in use (ADR 0575). The new version is up by now, so what goes wrong is a line in the log and nothing more. A
// server that names no image to keep is older than this or has no version to go back to, and nothing is removed.
func (e *ShellExecutor) removeOldImages(ctx context.Context, req DeployRequestedEvent, logs *logStream) {
	if req.Strategy == "compose" || req.StackID == "" || len(req.KeepImages) == 0 {
		return
	}
	ctx, cancel := cleanupCtx(ctx)
	defer cancel()
	repo, _, _ := strings.Cut(e.imageTag(req), ":")
	images, err := e.builtImages(ctx, repo, req.StackID)
	if err != nil {
		// The whole error also holds what Docker had printed: the images' environment, say.
		logs.step(LogPhaseDeploy, "old images not looked at: "+lastLine([]byte(err.Error())))
		return
	}
	old := oldImages(images, repo, append([]string{req.ID}, req.KeepImages...))
	for i, im := range old {
		if ctx.Err() != nil {
			logs.step(LogPhaseDeploy, fmt.Sprintf("%d more old images are left for the next deploy: Docker took too long", len(old)-i))
			return
		}
		ref := repo + ":" + im.deploy
		if err := e.removeImage(ctx, im.ID, ref); err != nil {
			logs.step(LogPhaseDeploy, "old image "+ref+" stays: "+lastLine([]byte(err.Error())))
			continue
		}
		logs.step(LogPhaseDeploy, "removed old image "+ref)
	}
}

// builtImages lists the images Nexul built for the stack, newest first. One from before builtForLabel is the stack's when it
// was built after the stack was made: an earlier stack may have had the name.
func (e *ShellExecutor) builtImages(ctx context.Context, repo, stackID string) ([]builtImage, error) {
	out, err := e.output(ctx, "docker", "image", "ls", "--filter", "reference="+repo+":*", "--format", "{{.Tag}}")
	if err != nil {
		return nil, err
	}
	tags := slices.DeleteFunc(strings.Fields(out), func(tag string) bool { return !deployTag.MatchString(tag) })
	if len(tags) == 0 {
		return nil, nil
	}
	slices.Sort(tags)
	slices.Reverse(tags)
	args := []string{"image", "inspect", "--format", "{{json .}}"}
	for _, tag := range tags {
		args = append(args, repo+":"+tag)
	}
	if out, err = e.output(ctx, "docker", args...); err != nil {
		return nil, err
	}
	var images []builtImage
	dec := json.NewDecoder(strings.NewReader(out))
	for _, tag := range tags {
		im := builtImage{deploy: tag}
		if err := dec.Decode(&im); err != nil {
			return nil, fmt.Errorf("read the image %s:%s: %w", repo, tag, err)
		}
		owner, labelled := im.Config.Labels[builtForLabel]
		if owner == stackID || (!labelled && deployTag.MatchString(stackID) && tag > stackID) {
			images = append(images, im)
		}
	}
	return images, nil
}

// oldImages picks what may go of images, which are newest first: not the newest keptImages, not those of the deploys in keep,
// and none that has a name somebody else gave it. Several deploys of one commit can share an image, which counts once.
func oldImages(images []builtImage, repo string, keep []string) []builtImage {
	var kept []string
	for _, im := range images {
		if len(kept) < keptImages && !slices.Contains(kept, im.ID) {
			kept = append(kept, im.ID)
		}
	}
	for _, im := range images {
		if slices.Contains(keep, im.deploy) {
			kept = append(kept, im.ID)
		}
	}
	return slices.DeleteFunc(images, func(im builtImage) bool { return slices.Contains(kept, im.ID) || im.namedByOthers(repo) })
}

func (im builtImage) namedByOthers(repo string) bool {
	return slices.ContainsFunc(im.Tags, func(ref string) bool {
		tag, ours := strings.CutPrefix(ref, repo+":")
		return !ours || !deployTag.MatchString(tag)
	}) || slices.ContainsFunc(im.Digests, func(ref string) bool { return !strings.HasPrefix(ref, repo+"@") })
}

// removeImage takes the name off an image, and with its last name the image. Docker refuses only the last name of an image that
// a container uses, so the containers, stopped ones too, are looked at first.
func (e *ShellExecutor) removeImage(ctx context.Context, id, ref string) error {
	used, err := e.output(ctx, "docker", "ps", "-a", "--filter", "ancestor="+id, "--format", "{{.Names}}")
	if err != nil {
		return err
	}
	if used != "" {
		return fmt.Errorf("the container %s uses it", strings.Join(strings.Fields(used), ", "))
	}
	return e.cmd(ctx, "", discardLog, "docker", "rmi", "--no-prune", "--", ref)
}
