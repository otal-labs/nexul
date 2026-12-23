package plays

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// unreachableQueue is a store any write reaching it panics on; the one read EnqueueRun makes answers empty.
type unreachableQueue struct{ QueueRepo }

func (unreachableQueue) ListQueuedByTargets(context.Context, TargetType, []string) ([]*QueueItem, error) {
	return nil, nil
}

// A write method a port gains is promoted to the real store unless the dry port holds it back; this fails until it does.
func TestDrySeam_EveryWriteStopsAtTheDryPort(t *testing.T) {
	rec := newDryRecord()
	ports := []struct {
		dry   any
		iface reflect.Type
		reads []string
	}{
		{dryQueue{QueueRepo: unreachableQueue{}, rec: rec}, reflect.TypeFor[QueueRepo](), []string{
			"GetQueueItem", "ListQueueByTarget", "QueuePlaysOnTarget", "PageQueueByTarget", "ListQueuedByTargets", "ListQueuedByPlay", "ListQueuedByWorkspace", "QueuedPeople", "ListDue",
			"NextNotBefore", "QueuedSince", "GetSweep", "ListOpenSweeps", "ListQueueBySweep", "SweepBusy", "BusyTargets",
			"SweepWorkingOn", "LockHeld", "LockOfTrail", "NextStartBy", "RunCaps", "CountStarted", "CountStartedOnTarget",
			"LastStartedOutcomes", "GetBreaker", "GetBreakerByID", "ListTrippedBreakers",
		}},
		{dryTrails{rec: rec}, reflect.TypeFor[TrailRepo](), []string{
			"GetTrail", "ListTrailsByTarget", "TrailPlaysOnTarget", "TicketProjects", "PageTrailsByTarget", "ListActiveTrailsByTargets", "ListRunningTrails", "ListCutTrails", "ListRecentTrails", "ListEndedTrailsWithRunningRound", "LatestTrailForChoices",
			"LatestTrailInConversation", "ListMemoryReads", "ListPlayRuns", "ListWaitingQuestions",
			"ListRunTargets",
		}},
		{dryPlays{tested: &AutoPlay{}}, reflect.TypeFor[Repo](), []string{
			"Get", "List", "GetByLabel", "AutomationNamesByLabel", "RunHealth", "RunStats", "GetAutoPlay", "ListAutoPlays",
			"ListEnabledAutoPlays", "ListEnabledScheduleAutoPlays", "LastSweeps", "ListHistory", "GetVersion",
		}},
	}
	for _, p := range ports {
		v := reflect.ValueOf(p.dry)
		for i := range p.iface.NumMethod() {
			m := p.iface.Method(i)
			if slices.Contains(p.reads, m.Name) {
				continue
			}
			t.Run(p.iface.Name()+"."+m.Name, func(t *testing.T) {
				assert.NotPanics(t, func() { v.MethodByName(m.Name).Call(zeroArgs(m.Type)) }, "%s would reach the store in a dry run", m.Name)
			})
		}
	}
}

// zeroArgs is a call's arguments with a background context, empty values behind pointers, and no variadic ones.
func zeroArgs(fn reflect.Type) []reflect.Value {
	n := fn.NumIn()
	if fn.IsVariadic() {
		n--
	}
	args := make([]reflect.Value, 0, n)
	for i := range n {
		in := fn.In(i)
		switch {
		case in == reflect.TypeFor[context.Context]():
			args = append(args, reflect.ValueOf(context.Background()))
		case in.Kind() == reflect.Pointer:
			args = append(args, reflect.New(in.Elem()))
		default:
			args = append(args, reflect.Zero(in))
		}
	}
	return args
}
