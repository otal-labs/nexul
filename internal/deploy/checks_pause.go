package deploy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	apperrs "github.com/otal-labs/nexul/internal/platform/errors"
	"github.com/otal-labs/nexul/internal/platform/eventbus"
	"github.com/otal-labs/nexul/internal/platform/ids"
)

const (
	// pauseHostnames and pauseStacks are the fewest hostnames, and the stacks they are on, that must be unreachable at once
	// to read as the server's own fault (ADR 0360).
	pauseHostnames = 3
	pauseStacks    = 2
	// maxPause is the longest an episode is held back: no outage is told later than this after it would have been.
	maxPause = 10 * time.Minute
	// runnersBack is how long after a start the runners may take to connect again, before which a machine without one says
	// nothing about it.
	runnersBack = time.Minute
)

// CheckReach is an enabled uptime check's newest result and where its hostname is served from.
type CheckReach struct {
	CheckID, StackID, Machine, Hostname string
	Status                              CheckStatus
	FailStreak                          int
	// Failing is that it has an open episode.
	Failing bool
}

// overdue is a check with failures enough for an episode it does not have.
func (r CheckReach) overdue() bool {
	return !r.Failing && r.Status == CheckUnreachable && r.FailStreak >= FailuresToOpen
}

// CheckPause is one stretch of the server not reaching its own hostnames: when it began to hold episodes back, and when
// that ended while the stretch went on.
type CheckPause struct {
	Since   time.Time
	EndedAt *time.Time
}

// ChecksPauseEvent is the instance.checks_paused and instance.checks_resumed payload: the episodes of unreachable uptime
// checks are held back, or no longer.
type ChecksPauseEvent struct {
	PausedSince time.Time `json:"paused_since" jsonschema:"When the hold began."`
	Hostnames   int       `json:"hostnames" jsonschema:"Hostnames the uptime checks probe."`
	Unreachable int       `json:"unreachable" jsonschema:"How many of them could not be reached though their machine is up."`
}

// SetMachineOnline wires whether a machine's runner is connected; unset, no outage reads as the server's own.
func (s *Service) SetMachineOnline(online func(machine string) bool) { s.machineOnline = online }

func (s *Service) reporting(stack *Stack) bool {
	return s.machineOnline != nil && s.machineOnline(stack.Machine)
}

// settleEpisodes opens the episodes of the uptime checks nothing answered since it last did, unless that looks like the server's own fault: then they are held back, once a stretch and for maxPause at
// most, and the Owners are told once. It answers how long until a hold ends.
func (s *Service) settleEpisodes(ctx context.Context) (next time.Duration, err error) {
	if wait := s.settleFrom.Sub(s.now()); wait > 0 {
		return wait, nil
	}
	// Kept when a write fails, so the retry still opens what this one could not.
	defer func() {
		if err == nil {
			clear(s.unanswered)
		}
	}()
	pause, err := s.checks.CheckPause(ctx)
	if err != nil {
		return 0, err
	}
	if pause == nil && len(s.unanswered) == 0 {
		return checkIdle, nil
	}
	reach, err := s.checks.UptimeReach(ctx)
	if err != nil {
		return 0, err
	}
	overdue := slices.DeleteFunc(slices.Clone(reach), func(r CheckReach) bool { return !r.overdue() })
	due := slices.DeleteFunc(slices.Clone(overdue), func(r CheckReach) bool { return !s.unanswered[r.CheckID] })
	now := s.now().UTC()
	e, own := s.ownFault(reach, false)
	if pause != nil {
		_, all := s.ownFault(reach, true)
		return s.keepPause(ctx, pause, e, own || all, overdue, due)
	}
	if !own || len(due) == 0 {
		return checkIdle, s.openEpisodes(ctx, due)
	}
	e.PausedSince = now
	return maxPause, s.checks.SetCheckPause(ctx, &CheckPause{Since: now}, eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChecksPaused, Payload: e})
}

// keepPause goes on with a stretch: it holds the overdue checks back, or opens them once maxPause has passed, and forgets
// the stretch when it no longer goesOn, asking what was held again at once, since it failed while nothing could be reached.
func (s *Service) keepPause(ctx context.Context, pause *CheckPause, e ChecksPauseEvent, goesOn bool, overdue, due []CheckReach) (time.Duration, error) {
	now, held := s.now().UTC(), pause.EndedAt == nil
	e.PausedSince = pause.Since
	if !goesOn && held {
		return checkIdle, errors.Join(s.probeNow(ctx, overdue, now), s.checks.SetCheckPause(ctx, nil, resumed(e)))
	}
	if !goesOn {
		return checkIdle, errors.Join(s.openEpisodes(ctx, due), s.checks.SetCheckPause(ctx, nil))
	}
	if left := maxPause - now.Sub(pause.Since); held && left > 0 {
		return left, nil
	}
	if !held {
		return checkIdle, s.openEpisodes(ctx, due)
	}
	// The episodes first: a failure between the two leaves the hold to end again rather than an outage untold.
	if err := s.openEpisodes(ctx, overdue); err != nil {
		return 0, err
	}
	pause.EndedAt = &now
	return checkIdle, s.checks.SetCheckPause(ctx, pause, resumed(e))
}

func resumed(e ChecksPauseEvent) eventbus.OutboxEvent {
	return eventbus.OutboxEvent{ID: ids.New(), Topic: TopicChecksResumed, Payload: e}
}

// ownFault reports whether most hostnames being unreachable is more likely the server's own way out than theirs, with
// what it counted. A hostname counts as unreachable only while its machine's runner is connected, since a machine that is
// gone explains it, or when every machine is gone at once, which is the server cut off from all of them. Checks in an open
// episode are left out unless open: their outage is known.
func (s *Service) ownFault(reach []CheckReach, open bool) (ChecksPauseEvent, bool) {
	counts := s.machinesThatCount(reach)
	hosts, answered, silent := map[string]bool{}, map[string]bool{}, map[string]string{}
	for _, r := range reach {
		if r.Status == CheckPending || (r.Failing && !open) {
			continue
		}
		hosts[r.Hostname] = true
		if r.Status != CheckUnreachable {
			answered[r.Hostname] = true
		}
		if r.Status == CheckUnreachable && counts[r.Machine] {
			silent[r.Hostname] = r.StackID
		}
	}
	stacks := map[string]bool{}
	// One path that answers is the hostname answering.
	maps.DeleteFunc(silent, func(host, _ string) bool { return answered[host] })
	for _, stackID := range silent {
		stacks[stackID] = true
	}
	e := ChecksPauseEvent{Hostnames: len(hosts), Unreachable: len(silent)}
	return e, e.Unreachable >= pauseHostnames && e.Unreachable*2 > e.Hostnames && len(stacks) >= pauseStacks
}

// machinesThatCount are the machines whose silent hostnames their own state does not explain: the ones with a runner
// connected, or all of several when none has one.
func (s *Service) machinesThatCount(reach []CheckReach) map[string]bool {
	online, anyOnline := map[string]bool{}, false
	if s.machineOnline == nil {
		return online
	}
	for _, r := range reach {
		if _, asked := online[r.Machine]; !asked {
			online[r.Machine] = s.machineOnline(r.Machine)
			anyOnline = anyOnline || online[r.Machine]
		}
	}
	if anyOnline || len(online) < 2 {
		return online
	}
	for machine := range online {
		online[machine] = true
	}
	return online
}

// probeNow makes every check of overdue due at once.
func (s *Service) probeNow(ctx context.Context, overdue []CheckReach, now time.Time) error {
	var errs []error
	for _, r := range overdue {
		_, err := s.checks.UpdateCheck(ctx, r.CheckID, func(c *Check) ([]eventbus.OutboxEvent, error) {
			if !c.Enabled {
				return nil, ErrCheckUnchanged
			}
			c.NextRunAt = &now
			return nil, nil
		})
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			errs = append(errs, fmt.Errorf("probe check %s again: %w", r.CheckID, err))
		}
	}
	return errors.Join(errs...)
}

// openEpisodes opens the episode of every check of overdue.
func (s *Service) openEpisodes(ctx context.Context, overdue []CheckReach) error {
	var errs []error
	for _, r := range overdue {
		err := s.updateCheck(ctx, &Check{ID: r.CheckID, StackID: r.StackID}, func(c *Check, info *checkInfo) ([]eventbus.OutboxEvent, error) {
			if !c.Enabled || c.FailingSince != nil || c.FailStreak < FailuresToOpen {
				return nil, ErrCheckUnchanged
			}
			if info == nil {
				return nil, errNeedStack
			}
			topic := c.openEpisode()
			return []eventbus.OutboxEvent{s.checksChanged(info.place), {ID: ids.New(), Topic: topic, Payload: c.episodeEvent(info)}}, nil
		})
		if err != nil && !errors.Is(err, apperrs.ErrNotFound) {
			errs = append(errs, fmt.Errorf("open the episode of check %s: %w", r.CheckID, err))
		}
	}
	return errors.Join(errs...)
}
